export enum Method {
  GET = "GET",
  POST = "POST",
  PUT = "PUT",
  DELETE = "DELETE",
  PATCH = "PATCH",
}

export type ResponseInterceptor = (r: Response, rq?: RequestInit) => void;

/** One finished fetch: either `response` or `error` is set. Headers and bodies sent are left out on purpose. */
export type Exchange = {
  method: string;
  url: string;
  durationMs: number;
  response?: Response;
  error?: unknown;
};

/** Called for every request, failed ones included. Must clone `response` before reading it. */
export type ExchangeListener = (exchange: Exchange) => void;

export interface TResponse<T> {
  status: number;
  error: boolean;
  data: T;
  response: Response;
  /** The server could not be reached; status is 0 or a gateway's. */
  networkError: boolean;
  /** Answered by the service worker from its cache. */
  fromCache: boolean;
  /** A write turned away while read-only. It was never sent. */
  refused?: boolean;
}

/** For a request that was not sent, because the session that wanted it ended. */
export const noAnswer = <T>(data: T): TResponse<T> => ({
  status: 0,
  error: true,
  data,
  response: Response.error(),
  networkError: false,
  fromCache: false,
});

/** Connection awareness, supplied by the app so this stays free of it. */
export type RequestHooks = {
  /** Writes that are never refused. */
  isExempt(url: string): boolean;
  /** Resolves true, having told the user why, if the write must not be sent. */
  refuseWrite(method: Method, url: string): Promise<boolean>;
  /** Changes when a session ends, so that its late answers can be ignored. */
  session?(): string | number;
  /** Extra headers for a GET. */
  getHeaders(): Record<string, string>;
  uploadStarted(): void;
  uploadFinished(): void;
  networkError(method: Method, url: string): void;
  response(info: {
    method: Method;
    url: string;
    response: Response;
    data: unknown;
    fromCache: boolean;
  }): Promise<void> | void;
};

let hooks: RequestHooks | null = null;

export function configureRequestHooks(next: RequestHooks | null) {
  hooks = next;
}

const GATEWAY_STATUSES = [502, 504, 521, 522, 523, 524, 530];

/** The result of a request that got no answer. Callers see an ordinary error. */
function noResponse<T>(networkError: boolean): TResponse<T> {
  return {
    status: 0,
    error: true,
    data: {} as T,
    response: Response.error(),
    networkError,
    fromCache: false,
  };
}

export type RequestArgs<T> = {
  url: string;
  body?: T;
  data?: FormData;
  signal?: AbortSignal;
  cache?: RequestCache;
  headers?: Record<string, string>;
};

export class Requests {
  private baseUrl: string;
  private token: () => string;
  private headers: Record<string, string> = {};
  private valid: () => boolean;
  private responseInterceptors: ResponseInterceptor[] = [];
  private exchangeListeners: ExchangeListener[] = [];

  addResponseInterceptor(interceptor: ResponseInterceptor) {
    this.responseInterceptors.push(interceptor);
  }

  addExchangeListener(listener: ExchangeListener) {
    this.exchangeListeners.push(listener);
  }

  private callExchangeListeners(exchange: Exchange) {
    for (const listener of this.exchangeListeners) {
      try {
        listener(exchange);
      } catch (e) {
        // Observing a request must never change its outcome.
        console.error(e);
      }
    }
  }

  private callResponseInterceptors(response: Response, request?: RequestInit) {
    this.responseInterceptors.forEach(i => i(response.clone(), request));
  }

  private url(rest: string): string {
    return this.baseUrl + rest;
  }

  constructor(
    baseUrl: string,
    token: string | (() => string) = "",
    headers: Record<string, string> = {},
    valid: () => boolean = () => true
  ) {
    this.baseUrl = baseUrl;
    this.token = typeof token === "string" ? () => token : token;
    this.headers = headers;
    this.valid = valid;
  }

  public get<T>(args: RequestArgs<T>): Promise<TResponse<T>> {
    return this.do<T>(Method.GET, args);
  }

  public post<T, U>(args: RequestArgs<T>): Promise<TResponse<U>> {
    return this.do<U>(Method.POST, args);
  }

  public put<T, U>(args: RequestArgs<T>): Promise<TResponse<U>> {
    return this.do<U>(Method.PUT, args);
  }

  public patch<T, U>(args: RequestArgs<T>): Promise<TResponse<U>> {
    return this.do<U>(Method.PATCH, args);
  }

  public delete<T>(args: RequestArgs<T>): Promise<TResponse<T>> {
    return this.do<T>(Method.DELETE, args);
  }

  private methodSupportsBody(method: Method): boolean {
    return method === Method.POST || method === Method.PUT || method === Method.PATCH;
  }

  private async do<T>(method: Method, rargs: RequestArgs<unknown>): Promise<TResponse<T>> {
    if (!this.valid()) return { ...noResponse<T>(false), refused: true };
    const explicit = new Headers();
    for (const [name, value] of Object.entries(rargs.headers ?? {})) explicit.set(name, value);
    const headers = new Headers(explicit);
    for (const [name, value] of Object.entries(this.headers)) headers.set(name, value);

    const payload: RequestInit = { method, signal: rargs.signal, headers };
    if (rargs.cache) payload.cache = rargs.cache;
    if (this.methodSupportsBody(method)) {
      if (rargs.data) {
        payload.body = rargs.data;
      } else {
        headers.set("Content-Type", "application/json");
        payload.body = JSON.stringify(rargs.body);
      }
    }

    const url = this.url(rargs.url);
    const isRead = method === Method.GET;
    const token = this.token();
    const session = hooks?.session?.();

    if (!isRead && hooks && !hooks.isExempt(url) && (await hooks.refuseWrite(method, url))) {
      // Refused, not queued: nothing is sent later.
      return { ...noResponse<T>(false), refused: true };
    }

    if (isRead && hooks) {
      for (const [name, value] of Object.entries(hooks.getHeaders())) headers.set(name, value);
    }
    const tenant = explicit.get("X-Tenant");
    if (tenant !== null) headers.set("X-Tenant", tenant);

    if (token !== "") headers.set("Authorization", token);

    // Collection changes can cancel a write while the offline guard is waiting.
    rargs.signal?.throwIfAborted();
    if (!this.valid() || hooks?.session?.() !== session) return { ...noResponse<T>(false), refused: true };
    const upload = !isRead && !!rargs.data;
    const started = performance.now();
    let response: Response;
    try {
      if (upload) hooks?.uploadStarted();
      response = await fetch(url, payload);
    } catch (error) {
      if (upload) hooks?.uploadFinished();
      if (!this.valid() || hooks?.session?.() !== session) return { ...noResponse<T>(false), refused: true };
      this.callExchangeListeners({ method, url, durationMs: performance.now() - started, error });
      // Cancelling is the caller's own doing and keeps rejecting.
      if (rargs.signal?.aborted || (error as Error)?.name === "AbortError") {
        throw error;
      }
      hooks?.networkError(method, url);
      return noResponse<T>(true);
    }
    if (upload) hooks?.uploadFinished();
    // An answer to an ended session says nothing about the current one: a late
    // 401 must not sign the next person out.
    const current = () => this.valid() && !rargs.signal?.aborted && hooks?.session?.() === session;
    if (!current()) return { ...noResponse<T>(false), refused: true };
    this.callExchangeListeners({ method, url, durationMs: performance.now() - started, response });
    this.callResponseInterceptors(response, payload);

    const data: T = await (async () => {
      if (response.status === 204) {
        return {} as T;
      }

      if (response.headers.get("Content-Type")?.startsWith("application/json")) {
        try {
          return await response.json();
        } catch (e) {
          return {} as T;
        }
      }

      return response.body as unknown as T;
    })();

    if (!current()) return { ...noResponse<T>(false), refused: true };
    const fromCache = response.headers.get("X-HB-Cache") === "hit";
    const unexpectedCache = isRead && fromCache && headers.has("X-HB-Network-Only");
    const networkError = GATEWAY_STATUSES.includes(response.status);
    if (networkError) {
      hooks?.networkError(method, url);
    } else if (current()) {
      await hooks?.response({ method, url, response, data, fromCache });
    }

    if (!current()) return { ...noResponse<T>(false), refused: true };
    return {
      status: response.status,
      error: !response.ok || unexpectedCache,
      data,
      response,
      networkError,
      fromCache,
    };
  }
}
