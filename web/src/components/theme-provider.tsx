import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react"

export type Theme = "light" | "dark" | "system"
const STORAGE_KEY = "grouter-theme"

function systemTheme(): "light" | "dark" {
  return window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light"
}
function initialTheme(): Theme {
  const stored = localStorage.getItem(STORAGE_KEY)
  return stored === "light" || stored === "dark" || stored === "system" ? stored : "system"
}
function applyTheme(theme: "light" | "dark") { document.documentElement.classList.toggle("dark", theme === "dark") }

type ThemeValue = { theme: Theme; resolvedTheme: "light" | "dark"; setTheme: (theme: Theme) => void }
const ThemeContext = createContext<ThemeValue>({ theme: "system", resolvedTheme: "light", setTheme: () => {} })

export function ThemeProvider({ children }: { children: ReactNode }) {
  const [theme, setThemeState] = useState<Theme>(initialTheme)
  const [systemMode, setSystemMode] = useState<"light" | "dark">(systemTheme)
  const resolvedTheme = theme === "system" ? systemMode : theme
  const setTheme = useCallback((next: Theme) => {
    localStorage.setItem(STORAGE_KEY, next)
    setThemeState(next)
  }, [])
  useEffect(() => { applyTheme(resolvedTheme) }, [resolvedTheme])
  useEffect(() => {
    if (theme !== "system") return
    const media = window.matchMedia("(prefers-color-scheme: dark)")
    const onChange = () => setSystemMode(systemTheme())
    media.addEventListener("change", onChange)
    return () => media.removeEventListener("change", onChange)
  }, [theme])
  const value = useMemo(() => ({ theme, resolvedTheme, setTheme }), [theme, resolvedTheme, setTheme])
  return <ThemeContext.Provider value={value}>{children}</ThemeContext.Provider>
}
// eslint-disable-next-line react-refresh/only-export-components
export function useTheme() { return useContext(ThemeContext) }
