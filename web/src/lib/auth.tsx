import { createContext, useContext, useEffect, useState, type ReactNode } from "react"
import { clearSessionToken, getCurrentUser, getSessionToken, login as loginRequest, logoutSession, setSessionToken, type User } from "@/lib/api"

export interface AuthContextValue {
  user: User | null
  isAuthenticated: boolean
  loading: boolean
  login: (username: string, password: string) => Promise<User>
  logout: () => Promise<void>
}

const AuthContext = createContext<AuthContextValue | null>(null)

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<User | null>(null)
  const [loading, setLoading] = useState(true)

  useEffect(() => {
    if (!getSessionToken()) { setLoading(false); return }
    getCurrentUser().then(setUser).catch(clearSessionToken).finally(() => setLoading(false))
  }, [])

  useEffect(() => {
    const expire = () => { clearSessionToken(); setUser(null) }
    window.addEventListener("grouter:session-expired", expire)
    return () => window.removeEventListener("grouter:session-expired", expire)
  }, [])

  async function login(username: string, password: string): Promise<User> {
    const result = await loginRequest(username, password)
    setSessionToken(result.token)
    setUser(result.user)
    return result.user
  }

  async function logout() {
    try { await logoutSession() } catch { /* clear the local session even if the server is unavailable */ }
    clearSessionToken()
    setUser(null)
  }

  return <AuthContext.Provider value={{ user, isAuthenticated: Boolean(user), loading, login, logout }}>{children}</AuthContext.Provider>
}

export function useAuth(): AuthContextValue {
  const ctx = useContext(AuthContext)
  if (!ctx) throw new Error("useAuth must be used within an AuthProvider")
  return ctx
}
