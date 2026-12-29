// Signing out, from the account menu and the More page. When this machine cannot reach its
// home the home refuses (lib/auth): the person stays signed in and `onRefused` says so.
import { useCallback } from "react";
import { useNavigate } from "react-router-dom";
import { useAuth } from "../../lib/auth";

export function useSignOut(onRefused: () => void): () => Promise<void> {
  const { logout } = useAuth();
  const nav = useNavigate();
  return useCallback(async () => {
    try {
      await logout();
    } catch {
      onRefused();
      return;
    }
    nav("/login", { replace: true });
  }, [logout, nav, onRefused]);
}
