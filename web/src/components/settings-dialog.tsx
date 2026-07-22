import { useState, type ComponentType } from "react"
import { Info, Monitor, Moon, Palette, Sun, UserCog } from "lucide-react"

import { Dialog, DialogContent } from "@/components/ui/dialog"
import { useTheme, type Theme } from "@/components/theme-provider"
import { useI18n, type Language } from "@/lib/i18n"
import { cn } from "@/lib/utils"
import type { User } from "@/lib/api"

type Tab = "account" | "general" | "about"
type Icon = ComponentType<{ className?: string }>

export function SettingsDialog({ open, onOpenChange, user }: { open: boolean; onOpenChange: (open: boolean) => void; user: User }) {
  const { t } = useI18n()
  const [tab, setTab] = useState<Tab>("general")
  const tabs: Array<{ id: Tab; label: string; icon: Icon }> = [
    { id: "account", label: t("Account"), icon: UserCog },
    { id: "general", label: t("General"), icon: Palette },
    { id: "about", label: t("About"), icon: Info },
  ]
  return <Dialog open={open} onOpenChange={onOpenChange}>
    <DialogContent className="grid h-[min(720px,85vh)] w-[min(960px,94vw)] max-w-none grid-cols-[210px_1fr] grid-rows-1 gap-0 overflow-hidden p-0">
      <aside className="flex flex-col gap-1 overflow-y-auto border-r bg-muted/35 p-3">
        <div className="px-2 pb-2 pt-1 text-xs font-medium uppercase tracking-wide text-muted-foreground">{t("User")}</div>
        {tabs.map(({ id, label, icon: TabIcon }) => <button key={id} type="button" onClick={() => setTab(id)} className={cn("flex items-center gap-2 rounded-md px-2.5 py-2 text-left text-sm transition-colors", tab === id ? "bg-accent font-medium text-accent-foreground" : "text-foreground/80 hover:bg-accent/50")}><TabIcon className="size-4 shrink-0" /><span>{label}</span></button>)}
      </aside>
      <section className="overflow-y-auto p-7">
        {tab === "account" && <AccountSettings user={user} />}
        {tab === "general" && <GeneralSettings />}
        {tab === "about" && <AboutSettings />}
      </section>
    </DialogContent>
  </Dialog>
}

function PageHeader({ title, description }: { title: string; description: string }) {
  return <div><h2 className="text-xl font-semibold tracking-tight">{title}</h2><p className="mt-1 text-sm text-muted-foreground">{description}</p></div>
}

function AccountSettings({ user }: { user: User }) {
  const { t } = useI18n()
  return <div className="max-w-2xl space-y-6"><PageHeader title={t("Account")} description={t("Your profile and access level.")} /><div className="grid gap-4 rounded-xl border bg-card p-5"><div><p className="text-xs text-muted-foreground">{t("Username")}</p><p className="mt-1 font-medium">{user.username}</p></div><div><p className="text-xs text-muted-foreground">{t("Role")}</p><p className="mt-1 font-medium">{user.is_admin ? t("Administrator") : t("Member")}</p></div></div></div>
}

function GeneralSettings() {
  const { theme, setTheme } = useTheme()
  const { language, setLanguage, t } = useI18n()
  const themes: Array<{ value: Theme; label: string; icon: Icon }> = [
    { value: "light", label: t("Light"), icon: Sun }, { value: "dark", label: t("Dark"), icon: Moon }, { value: "system", label: t("System"), icon: Monitor },
  ]
  const languages: Array<{ value: Language; label: string }> = [{ value: "en", label: t("English") }, { value: "zh-CN", label: t("Simplified Chinese") }]
  return <div className="max-w-2xl space-y-6">
    <PageHeader title={t("General")} description={t("Appearance and per-device preferences.")} />
    <div className="rounded-xl border bg-card p-5"><h3 className="font-medium">{t("Theme")}</h3><p className="mb-4 mt-1 text-sm text-muted-foreground">{t("Choose the dashboard color scheme. System follows your OS.")}</p><div className="grid max-w-lg grid-cols-3 gap-3">{themes.map(({ value, label, icon: ThemeIcon }) => <button key={value} type="button" onClick={() => setTheme(value)} className={cn("flex flex-col items-center gap-2 rounded-lg border px-3 py-4 text-sm transition-colors", theme === value ? "border-primary bg-primary/10 text-primary" : "border-border hover:bg-muted")}><ThemeIcon className="size-5" />{label}</button>)}</div></div>
    <div className="rounded-xl border bg-card p-5"><h3 className="font-medium">{t("Language")}</h3><p className="mb-4 mt-1 text-sm text-muted-foreground">{t("Choose the language used across the dashboard.")}</p><div className="grid max-w-lg grid-cols-2 gap-3">{languages.map(({ value, label }) => <button key={value} type="button" onClick={() => setLanguage(value)} className={cn("rounded-lg border px-4 py-3 text-left text-sm font-medium transition-colors", language === value ? "border-primary bg-primary/10 text-primary" : "border-border hover:bg-muted")}>{label}</button>)}</div></div>
  </div>
}

function AboutSettings() {
  const { t } = useI18n()
  return <div className="max-w-2xl space-y-6"><PageHeader title={t("About")} description={t("gRouter is a unified AI model gateway.")} /><div className="rounded-xl border bg-card p-5"><div className="flex items-center gap-3"><img src="/logo.png" alt="gRouter" className="size-9" /><div><p className="font-semibold">gRouter</p><p className="text-sm text-muted-foreground">OpenAI-compatible model routing</p></div></div></div></div>
}
