// Auth state shared between App and the route components.
// TanStack Router v1 has no useOutletContext, so route components read
// auth from this React context instead of closing over App's state.
import { createContext, useContext } from 'react';

export const AuthContext = createContext(null);

export function useAuth() {
  const auth = useContext(AuthContext);
  if (!auth) throw new Error('useAuth must be called inside <AuthContext.Provider>');
  return auth;
}
