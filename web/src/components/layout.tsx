import { useEffect, useState } from "react"
import { Outlet, NavLink, useNavigate } from "react-router-dom"
import { useAuth } from "@/lib/auth"
import { Radio, Key, ScrollText, LogOut, Cpu, Settings, PanelLeft, Route, SquareTerminal, TicketPercent, WalletCards, Users, LayoutDashboard, BookOpen } from "lucide-react"
import { Button } from "@/components/ui/button"
import { SettingsDialog } from "@/components/settings-dialog"
import { useI18n } from "@/lib/i18n"
import { cn } from "@/lib/utils"

const navItemClass = ({ isActive }: { isActive: boolean }) =>
  cn(
    "group flex items-center gap-2 rounded-md p-2 text-sm font-medium transition-colors",
    isActive
      ? "bg-sidebar-accent text-sidebar-accent-foreground"
      : "text-sidebar-foreground/75 hover:bg-sidebar-accent/60 hover:text-sidebar-accent-foreground"
  )

export function Layout() {
  const { user, isAuthenticated, loading, logout } = useAuth()
  const navigate = useNavigate()
  const { t } = useI18n()
  const [collapsed, setCollapsed] = useState(false)
  const [settingsOpen, setSettingsOpen] = useState(false)

  useEffect(() => {
    if (!loading && !isAuthenticated) {
      navigate("/login", { replace: true })
    }
  }, [loading, isAuthenticated, navigate])

  if (loading) {
    return (
      <div className="flex h-screen items-center justify-center">
        <p className="text-muted-foreground">Loading...</p>
      </div>
    )
  }

  if (!isAuthenticated) return null

  return (
    <div className="flex h-screen overflow-hidden bg-background">
      <aside
        className={cn(
          "flex shrink-0 flex-col border-r border-sidebar-border bg-sidebar-background transition-[width] duration-150",
          collapsed ? "w-[64px]" : "w-[244px]"
        )}
      >
        <div className={cn("flex h-[64px] items-center gap-3 px-4", collapsed && "justify-center px-0")}>
          <img src="/logo.png" alt="gRouter" className="size-6 shrink-0" />
          {!collapsed && (
            <h1 className="text-[17px] font-bold leading-tight tracking-[-0.03em] text-foreground">gRouter</h1>
          )}
        </div>
        <nav className="flex-1 space-y-0.5 p-3">
          {user?.is_admin && <>
            {!collapsed && <div className="px-2 pb-1 pt-2 text-xs font-medium text-muted-foreground/70">{t("Administration")}</div>}
            <NavLink to="/providers" className={navItemClass} title={t("Providers")}>
              <Radio className="size-4 shrink-0" />
              {!collapsed && t("Providers")}
            </NavLink>
            <NavLink to="/models" className={navItemClass} title="Models">
              <Cpu className="size-4 shrink-0" />
              {!collapsed && t("Models")}
            </NavLink>
            <NavLink to="/routes" className={navItemClass} title="Routes">
              <Route className="size-4 shrink-0" />
              {!collapsed && t("Routes")}
            </NavLink>
            <NavLink to="/users" className={navItemClass} title="Users">
              <Users className="size-4 shrink-0" />
              {!collapsed && t("Users")}
            </NavLink>
            <NavLink to="/redemption-codes" className={navItemClass} title="Redemption Codes">
              <TicketPercent className="size-4 shrink-0" />
              {!collapsed && t("Redemption Codes")}
            </NavLink>
          </>}
          {collapsed && user?.is_admin && <div className="mx-2 my-3 border-t border-sidebar-border" />}
          {!collapsed && <div className={cn("px-2 pb-1 text-xs font-medium text-muted-foreground/70", user?.is_admin ? "pt-4" : "pt-2")}>{t("Workspace")}</div>}
          <NavLink to="/overview" className={navItemClass} title={t("Overview")}>
            <LayoutDashboard className="size-4 shrink-0" />
            {!collapsed && t("Overview")}
          </NavLink>
          <NavLink to="/playground" className={navItemClass} title="Playground">
            <SquareTerminal className="size-4 shrink-0" />
            {!collapsed && t("Playground")}
          </NavLink>
          <NavLink to="/docs" className={navItemClass} title={t("Docs")}>
            <BookOpen className="size-4 shrink-0" />
            {!collapsed && t("Docs")}
          </NavLink>
          <NavLink to="/keys" className={navItemClass} title={t("Keys")}>
            <Key className="size-4 shrink-0" />
            {!collapsed && t("Keys")}
          </NavLink>
          <NavLink to="/logs" className={navItemClass} title="Logs">
            <ScrollText className="size-4 shrink-0" />
            {!collapsed && t("Logs")}
          </NavLink>
          <NavLink to="/wallet" className={navItemClass} title="Wallet">
            <WalletCards className="size-4 shrink-0" />
            {!collapsed && t("Wallet")}
          </NavLink>
        </nav>
        <div className="p-3">
          <Button variant="ghost" size="sm" className={cn("mb-1 w-full gap-2 text-muted-foreground hover:text-foreground", collapsed ? "justify-center px-0" : "justify-start")} onClick={() => setSettingsOpen(true)} title={t("Settings")}>
            <Settings className="h-4 w-4 shrink-0" />
            {!collapsed && <span>{t("Settings")}</span>}
          </Button>
          <Button
            variant="ghost"
            size="sm"
            className={cn("w-full gap-2 text-muted-foreground hover:text-foreground", collapsed ? "justify-center px-0" : "justify-start")}
            onClick={() => {
              void logout().then(() => navigate("/login", { replace: true }))
            }}
            title={t("Log out")}
          >
            <LogOut className="h-4 w-4 shrink-0" />
            {!collapsed && <span className="min-w-0"><span className="block truncate">{user?.username}</span><span className="block text-[10px] font-normal opacity-65">{t("Log out")}</span></span>}
          </Button>
        </div>
      </aside>
      <main className="relative flex-1 overflow-auto bg-background">
        <button
          type="button"
          onClick={() => setCollapsed((v) => !v)}
          title={collapsed ? "Expand sidebar" : "Collapse sidebar"}
          className="absolute left-4 top-4 z-10 grid size-8 place-items-center rounded-md text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
        >
          <PanelLeft className="size-4" />
        </button>
        <div className="console-page">
          <Outlet />
        </div>
      </main>
      {user && <SettingsDialog open={settingsOpen} onOpenChange={setSettingsOpen} user={user} />}
    </div>
  )
}
