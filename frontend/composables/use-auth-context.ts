import type { CookieRef } from "nuxt/app";
import { ref, shallowRef, type ShallowRef } from "vue";
import { resetCollectionCaches } from "./use-collection-cache";
import { resetCollections } from "./use-collections";
import { apiLog } from "~~/lib/diagnostics/api-log";
import type { PublicApi } from "~~/lib/api/public";
import type { UserOut } from "~~/lib/api/types/data-contracts";
import type { UserClient } from "~~/lib/api/user";
import { endOfflineSession, startOfflineSession } from "./use-connectivity";
import type { SerializedAuthenticationCredential } from "~~/lib/webauthn";

// This one named async-data entry contains only the public server status,
// including which sign-in methods are enabled. All other entries are cleared.
export const PUBLIC_AUTH_STATUS_KEY = "homebox:public-auth-status";

export interface IAuthContext {
  get token(): boolean | null;
  get attachmentToken(): string | null;
  get sessionVersion(): number;

  /**
   * The current user object for the session. This is undefined if the session is not authorized.
   */
  user?: UserOut;

  /**
   * Returns true if the session is authorized.
   */
  isAuthorized(): boolean;

  /**
   * Invalidates the session by removing the token and the expiresAt. Resolves
   * once the cached data is gone too.
   */
  invalidateSession(): Promise<void>;

  /**
   * Logs out the user and calls the invalidateSession method.
   */
  logout(api: UserClient): ReturnType<UserClient["user"]["logout"]>;

  /**
   * Logs in the user and sets the authorization context via cookies
   */
  login(api: PublicApi, email: string, password: string, stayLoggedIn: boolean): ReturnType<PublicApi["login"]>;

  /**
   * Signs in using a WebAuthn passkey assertion.
   */
  loginWithPasskey(
    api: PublicApi,
    challengeId: string,
    credential: SerializedAuthenticationCredential,
    stayLoggedIn: boolean,
    signal?: AbortSignal
  ): ReturnType<PublicApi["passkeyLoginFinish"]>;
}

class AuthContext implements IAuthContext {
  private static _instance?: AuthContext;

  private static readonly cookieTokenKey = "hb.auth.session";
  private static readonly cookieAttachmentTokenKey = "hb.auth.attachment_token";

  private readonly nuxtApp = useNuxtApp();
  private _user = shallowRef<UserOut>();
  private _sessionVersion = ref(0);
  private _token: ShallowRef<{ cookie: CookieRef<string | boolean | null> }>;
  private _attachmentToken: ShallowRef<{ cookie: CookieRef<string | null> }>;

  get user() {
    return this._user.value;
  }

  set user(value: UserOut | undefined) {
    this._user.value = value;
  }

  get sessionVersion() {
    return this._sessionVersion.value;
  }

  get token() {
    return this._token.value.cookie.value === "true" || this._token.value.cookie.value === true;
  }

  get attachmentToken() {
    return this._attachmentToken.value.cookie.value;
  }

  private constructor(token: string, attachmentToken: string) {
    const path = useAppBase();
    // A stable outer ref lets existing watchers observe replacement cookie refs.
    this._token = shallowRef({ cookie: useCookie<string | boolean | null>(token, { path }) });
    this._attachmentToken = shallowRef({ cookie: useCookie<string | null>(attachmentToken, { path }) });
  }

  static get instance() {
    if (!this._instance) {
      this._instance = new AuthContext(AuthContext.cookieTokenKey, AuthContext.cookieAttachmentTokenKey);
    }

    return this._instance;
  }

  isExpired() {
    return !this.token;
  }

  isAuthorized() {
    console.debug("isAuthorized", this.token);
    return this.token;
  }

  invalidateSession() {
    return this.nuxtApp.runWithContext(() => this.clearSession());
  }

  private clearSession() {
    this.user = undefined;

    // Delete the cookies at the app base path.
    const path = useAppBase();
    const cleared = endOfflineSession();
    this._token.value = { cookie: useCookie<string | boolean | null>(AuthContext.cookieTokenKey, { path }) };
    this._attachmentToken.value = { cookie: useCookie<string | null>(AuthContext.cookieAttachmentTokenKey, { path }) };
    this._token.value.cookie.value = null;
    this._attachmentToken.value.cookie.value = null;
    this.resetAccount();
    console.log("Session invalidated");
    return cleared;
  }

  private refreshCookiesFromServer() {
    // Re-read cookies written by the backend with the exact AppBase path,
    // Secure, HttpOnly, and SameSite flags instead of rewriting root-path copies.
    const path = useAppBase();
    this._attachmentToken.value = { cookie: useCookie<string | null>(AuthContext.cookieAttachmentTokenKey, { path }) };
    this._token.value = { cookie: useCookie<string | boolean | null>(AuthContext.cookieTokenKey, { path }) };
  }

  private resetAccount() {
    this.user = undefined;
    this._sessionVersion.value++;
    clearNuxtData(key => key !== PUBLIC_AUTH_STATUS_KEY);
    resetCollections();
    resetCollectionCaches();
  }

  private startSession() {
    this.nuxtApp.runWithContext(() => {
      startOfflineSession();
      this.resetAccount();
      this.refreshCookiesFromServer();
      // Cache clients created before the cookie refresh must not retain the old token.
      resetCollectionCaches();
    });
  }

  async login(api: PublicApi, email: string, password: string, stayLoggedIn: boolean) {
    const r = await api.login(email, password, stayLoggedIn);

    if (!r.error) {
      this.startSession();
    }

    return r;
  }

  async loginWithPasskey(
    api: PublicApi,
    challengeId: string,
    credential: SerializedAuthenticationCredential,
    stayLoggedIn: boolean,
    signal?: AbortSignal
  ) {
    const r = await api.passkeyLoginFinish(challengeId, credential, stayLoggedIn, signal);

    if (!r.error && !signal?.aborted) {
      this.startSession();
    }

    return r;
  }

  async logout(api: UserClient) {
    const r = await api.user.logout();

    if (!r.error) {
      await this.invalidateSession();
      // The next person to sign in here should not see this session's requests. An expired
      // session keeps them: they explain why it ended.
      apiLog.clear();
    }

    return r;
  }
}

export function useAuthContext(): IAuthContext {
  return AuthContext.instance;
}
