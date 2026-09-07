import { useEffect, useState } from "react"
import { Outlet, NavLink, useNavigate } from "react-router"
import { useAuth } from "@/lib/auth"
import { Radio, Key, ScrollText, LogOut, Cpu, Settings, PanelLeft, Route, SquareTerminal, TicketPercent, WalletCards, Users, UserRoundCog, LayoutDashboard, BookOpen, Blocks } from "lucide-react"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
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
  const userInitials = user?.username.trim().slice(0, 2).toUpperCase() || "?"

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
            <NavLink to="/services" className={navItemClass} title={t("Services")}>
              <Blocks className="size-4 shrink-0" />
              {!collapsed && t("Services")}
            </NavLink>
            <NavLink to="/users" className={navItemClass} title="Users">
              <Users className="size-4 shrink-0" />
              {!collapsed && t("Users")}
            </NavLink>
            <NavLink to="/user-groups" className={navItemClass} title={t("User Groups")}>
              <UserRoundCog className="size-4 shrink-0" />
              {!collapsed && t("User Groups")}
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
          <DropdownMenu className="block w-full">
            <DropdownMenuTrigger
              className={cn(
                "flex h-10 w-full items-center gap-2.5 rounded-lg p-1.5 text-left text-sm font-medium text-sidebar-foreground outline-none transition-colors hover:bg-sidebar-accent focus-visible:ring-2 focus-visible:ring-sidebar-ring/40",
                collapsed && "justify-center"
              )}
              aria-label={user?.username}
              title={collapsed ? user?.username : undefined}
            >
              <span className="grid size-7 shrink-0 place-items-center rounded-full bg-primary/15 text-[10px] font-semibold tracking-wide text-primary">
                {userInitials}
              </span>
              {!collapsed && <span className="min-w-0 flex-1 truncate">{user?.username}</span>}
            </DropdownMenuTrigger>
            <DropdownMenuContent
              side="top"
              align="start"
              className="mb-2 w-[220px] rounded-xl border-sidebar-border bg-popover p-1.5 shadow-[0_12px_32px_oklch(0_0_0/0.12)]"
            >
              <div className="flex items-center gap-2.5 px-2 py-1.5">
                <span className="grid size-6 shrink-0 place-items-center rounded-full bg-primary/15 text-[9px] font-semibold tracking-wide text-primary">
                  {userInitials}
                </span>
                <span className="min-w-0 truncate text-sm font-medium">{user?.username}</span>
              </div>
              <DropdownMenuSeparator className="my-1.5 bg-border" />
              <DropdownMenuItem className="gap-2.5 rounded-md py-2" onClick={() => setSettingsOpen(true)}>
                <Settings className="size-4 text-muted-foreground" />
                <span>{t("Settings")}</span>
              </DropdownMenuItem>
              <DropdownMenuItem
                className="gap-2.5 rounded-md py-2"
                onClick={() => {
                  void logout().then(() => navigate("/login", { replace: true }))
                }}
              >
                <LogOut className="size-4 text-muted-foreground" />
                <span>{t("Log out")}</span>
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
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
