import { useEffect, useState } from "react"
import { Outlet, NavLink, useNavigate } from "react-router"
import { useAuth } from "@/lib/auth"
import { Key, ScrollText, LogOut, Cpu, Radio, Route as RouteIcon, Settings, PanelLeft, SquareTerminal, TicketPercent, WalletCards, Users, UserRoundCog, LayoutDashboard, BookOpen, BadgeDollarSign, type LucideIcon } from "lucide-react"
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

const navGroups: { label: string; adminOnly?: boolean; items: { to: string; label: string; icon: LucideIcon }[] }[] = [
  {
    label: "Workspace",
    items: [
      { to: "/overview", label: "Overview", icon: LayoutDashboard },
      { to: "/available-models", label: "Model Pricing", icon: BadgeDollarSign },
      { to: "/keys", label: "API Keys", icon: Key },
      { to: "/logs", label: "Request Logs", icon: ScrollText },
      { to: "/wallet", label: "Wallet", icon: WalletCards },
      { to: "/playground", label: "Playground", icon: SquareTerminal },
      { to: "/docs", label: "Docs", icon: BookOpen },
    ],
  },
  {
    label: "Admin",
    adminOnly: true,
    items: [
      { to: "/providers", label: "Providers", icon: Radio },
      { to: "/models", label: "Models", icon: Cpu },
      { to: "/routes", label: "Model Routes", icon: RouteIcon },
      { to: "/users", label: "Users", icon: Users },
      { to: "/user-groups", label: "User Groups", icon: UserRoundCog },
      { to: "/redemption-codes", label: "Redemption Codes", icon: TicketPercent },
    ],
  },
]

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
          <img src="/logo.svg" alt="gRouter" className="size-6 shrink-0" />
          {!collapsed && (
            <h1 className="text-[17px] font-bold leading-tight tracking-[-0.03em] text-foreground">gRouter</h1>
          )}
        </div>
        <nav className="flex-1 space-y-4 overflow-y-auto p-3">
          {navGroups.filter((group) => !group.adminOnly || user?.is_admin).map((group) => (
            <div key={group.label} className="space-y-0.5">
              {collapsed
                ? <div className="mx-2 mb-2 h-px bg-sidebar-border" />
                : <div className="px-2 pb-1 text-xs font-medium text-sidebar-foreground/50">{t(group.label)}</div>}
              {group.items.map(({ to, label, icon: Icon }) => (
                <NavLink key={to} to={to} className={navItemClass} title={t(label)}>
                  <Icon className="size-4 shrink-0" />
                  {!collapsed && t(label)}
                </NavLink>
              ))}
            </div>
          ))}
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
