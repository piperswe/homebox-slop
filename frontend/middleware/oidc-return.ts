import { consumeOIDCReturn } from "~/lib/oidc-return";

export default defineNuxtRouteMiddleware(to => {
  if (!import.meta.client || to.path !== "/home" || to.query.oidc_return !== "1") return;
  const target = consumeOIDCReturn(useRouter(), useAppBase());
  const auth = useAuthContext();
  return navigateTo((auth.user && target) || "/home", { replace: true });
});
