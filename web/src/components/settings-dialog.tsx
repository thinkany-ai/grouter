import { useEffect, useState, type ComponentType } from "react"
import { HardDrive, Info, Monitor, Moon, Palette, Sun, UserCog } from "lucide-react"

import { Dialog, DialogContent } from "@/components/ui/dialog"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { useTheme, type Theme } from "@/components/theme-provider"
import { useI18n, type Language } from "@/lib/i18n"
import { cn } from "@/lib/utils"
import { changePassword, getStorageSettings, testStorageSettings, updateStorageSettings, type User } from "@/lib/api"

type Tab = "account" | "general" | "storage" | "about"
type Icon = ComponentType<{ className?: string }>

export function SettingsDialog({ open, onOpenChange, user }: { open: boolean; onOpenChange: (open: boolean) => void; user: User }) {
  const { t } = useI18n()
  const [tab, setTab] = useState<Tab>("general")
  const groups: Array<{ label: string; tabs: Array<{ id: Tab; label: string; icon: Icon }> }> = [
    {
      label: t("User"),
      tabs: [
        { id: "account", label: t("Account"), icon: UserCog },
        { id: "general", label: t("General"), icon: Palette },
        { id: "about", label: t("About"), icon: Info },
      ],
    },
    ...(user.is_admin ? [{
      label: t("System"),
      tabs: [{ id: "storage" as Tab, label: t("Storage"), icon: HardDrive }],
    }] : []),
  ]
  return <Dialog open={open} onOpenChange={onOpenChange}>
    <DialogContent className="grid h-[min(720px,85vh)] w-[min(960px,94vw)] max-w-none grid-cols-[210px_1fr] grid-rows-1 gap-0 overflow-hidden p-0">
      <aside className="flex flex-col gap-1 overflow-y-auto border-r bg-muted/35 p-3">
        {groups.map((group, gi) => <div key={group.label} className={cn("flex flex-col gap-1", gi > 0 && "mt-4")}>
          <div className="px-2 pb-2 pt-1 text-xs font-medium uppercase tracking-wide text-muted-foreground">{group.label}</div>
          {group.tabs.map(({ id, label, icon: TabIcon }) => <button key={id} type="button" onClick={() => setTab(id)} className={cn("flex items-center gap-2 rounded-md px-2.5 py-2 text-left text-sm transition-colors", tab === id ? "bg-accent font-medium text-accent-foreground" : "text-foreground/80 hover:bg-accent/50")}><TabIcon className="size-4 shrink-0" /><span>{label}</span></button>)}
        </div>)}
      </aside>
      <section className="overflow-y-auto p-7">
        {tab === "account" && <AccountSettings user={user} />}
        {tab === "general" && <GeneralSettings />}
        {tab === "storage" && user.is_admin && <StorageSettings />}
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
  return <div className="max-w-2xl space-y-6">
    <PageHeader title={t("Account")} description={t("Your profile and access level.")} />
    <div className="grid gap-4 rounded-xl border bg-card p-5"><div><p className="text-xs text-muted-foreground">{t("Username")}</p><p className="mt-1 font-medium">{user.username}</p></div><div><p className="text-xs text-muted-foreground">{t("Role")}</p><p className="mt-1 font-medium">{user.is_admin ? t("Administrator") : t("Member")}</p></div></div>
    <ChangePasswordCard />
  </div>
}

function ChangePasswordCard() {
  const { t } = useI18n()
  const [current, setCurrent] = useState("")
  const [next, setNext] = useState("")
  const [confirm, setConfirm] = useState("")
  const [saving, setSaving] = useState(false)
  const [message, setMessage] = useState<{ kind: "ok" | "error"; text: string } | null>(null)

  const submit = async () => {
    if (next !== confirm) {
      setMessage({ kind: "error", text: t("Passwords do not match.") })
      return
    }
    setSaving(true)
    setMessage(null)
    try {
      await changePassword(current, next)
      setCurrent("")
      setNext("")
      setConfirm("")
      setMessage({ kind: "ok", text: t("Password updated.") })
    } catch (e) {
      setMessage({ kind: "error", text: String(e).includes("current password is incorrect") ? t("Current password is incorrect.") : t("Failed to update password") })
    } finally {
      setSaving(false)
    }
  }

  return <div className="space-y-4 rounded-xl border bg-card p-5">
    <div><h3 className="font-medium">{t("Change password")}</h3><p className="mt-1 text-sm text-muted-foreground">{t("Update your login password. Other signed-in sessions will be signed out.")}</p></div>
    <div className="grid gap-2"><Label htmlFor="current-password">{t("Current password")}</Label><Input id="current-password" type="password" value={current} onChange={e => setCurrent(e.target.value)} autoComplete="current-password" /></div>
    <div className="grid grid-cols-2 gap-4">
      <div className="grid gap-2"><Label htmlFor="new-password">{t("New password")}</Label><Input id="new-password" type="password" value={next} onChange={e => setNext(e.target.value)} placeholder={t("At least 6 characters")} autoComplete="new-password" /></div>
      <div className="grid gap-2"><Label htmlFor="confirm-password">{t("Confirm new password")}</Label><Input id="confirm-password" type="password" value={confirm} onChange={e => setConfirm(e.target.value)} autoComplete="new-password" /></div>
    </div>
    <p className="text-xs text-muted-foreground">{t("Use 6–72 characters.")}</p>
    {message && <p className={cn("text-sm", message.kind === "ok" ? "text-emerald-600 dark:text-emerald-400" : "text-destructive")}>{message.text}</p>}
    <Button onClick={submit} disabled={saving || !current || next.length < 6}>{saving ? t("Updating…") : t("Update password")}</Button>
  </div>
}

function GeneralSettings() {
  const { theme, setTheme } = useTheme()
  const { language, setLanguage, t } = useI18n()
  const themes: Array<{ value: Theme; label: string; icon: Icon }> = [
    { value: "light", label: t("Light"), icon: Sun }, { value: "dark", label: t("Dark"), icon: Moon }, { value: "system", label: t("Follow system"), icon: Monitor },
  ]
  const languages: Array<{ value: Language; label: string }> = [{ value: "en", label: t("English") }, { value: "zh-CN", label: t("Simplified Chinese") }]
  return <div className="max-w-2xl space-y-6">
    <PageHeader title={t("General")} description={t("Appearance and per-device preferences.")} />
    <div className="rounded-xl border bg-card p-5"><h3 className="font-medium">{t("Theme")}</h3><p className="mb-4 mt-1 text-sm text-muted-foreground">{t("Choose the dashboard color scheme. System follows your OS.")}</p><div className="grid max-w-lg grid-cols-3 gap-3">{themes.map(({ value, label, icon: ThemeIcon }) => <button key={value} type="button" onClick={() => setTheme(value)} className={cn("flex flex-col items-center gap-2 rounded-lg border px-3 py-4 text-sm transition-colors", theme === value ? "border-primary bg-primary/10 text-primary" : "border-border hover:bg-muted")}><ThemeIcon className="size-5" />{label}</button>)}</div></div>
    <div className="rounded-xl border bg-card p-5"><h3 className="font-medium">{t("Language")}</h3><p className="mb-4 mt-1 text-sm text-muted-foreground">{t("Choose the language used across the dashboard.")}</p><div className="grid max-w-lg grid-cols-2 gap-3">{languages.map(({ value, label }) => <button key={value} type="button" onClick={() => setLanguage(value)} className={cn("rounded-lg border px-4 py-3 text-left text-sm font-medium transition-colors", language === value ? "border-primary bg-primary/10 text-primary" : "border-border hover:bg-muted")}>{label}</button>)}</div></div>
  </div>
}

function StorageSettings() {
  const { t } = useI18n()
  const [form, setForm] = useState({ endpoint: "", region: "", bucket: "", access_key_id: "", secret_access_key: "", public_base_url: "", path_prefix: "" })
  const [secretSet, setSecretSet] = useState(false)
  const [enabled, setEnabled] = useState(false)
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [testing, setTesting] = useState(false)
  const [message, setMessage] = useState<{ kind: "ok" | "error"; text: string } | null>(null)

  useEffect(() => {
    getStorageSettings()
      .then(s => {
        setForm({ endpoint: s.endpoint, region: s.region, bucket: s.bucket, access_key_id: s.access_key_id, secret_access_key: "", public_base_url: s.public_base_url, path_prefix: s.path_prefix })
        setSecretSet(s.secret_access_key_set)
        setEnabled(s.enabled)
      })
      .catch(e => setMessage({ kind: "error", text: String(e) }))
      .finally(() => setLoading(false))
  }, [])

  const save = async () => {
    setSaving(true)
    setMessage(null)
    try {
      const s = await updateStorageSettings(form)
      setSecretSet(s.secret_access_key_set)
      setEnabled(s.enabled)
      setForm(f => ({ ...f, secret_access_key: "" }))
      setMessage({ kind: "ok", text: t("Storage settings saved.") })
    } catch (e) {
      setMessage({ kind: "error", text: String(e) })
    } finally {
      setSaving(false)
    }
  }

  const test = async () => {
    setTesting(true)
    setMessage(null)
    try {
      const { url } = await testStorageSettings()
      setMessage({ kind: "ok", text: t("Test upload succeeded: {url}").replace("{url}", url) })
    } catch (e) {
      setMessage({ kind: "error", text: String(e) })
    } finally {
      setTesting(false)
    }
  }

  const field = (key: keyof typeof form, label: string, placeholder: string, type = "text") =>
    <div className="grid gap-2">
      <Label>{label}</Label>
      <Input type={type} value={form[key]} placeholder={placeholder} onChange={e => setForm(f => ({ ...f, [key]: e.target.value }))} />
    </div>

  return <div className="max-w-2xl space-y-6">
    <PageHeader title={t("Storage")} description={t("Rehost generated media — images, video, audio and music — on your own S3-compatible storage. When configured, the URLs returned to callers point to your storage instead of the upstream provider.")} />
    {loading ? <p className="text-sm text-muted-foreground">{t("Loading…")}</p> : <div className="space-y-5 rounded-xl border bg-card p-5">
      <div className="flex items-center justify-between">
        <h3 className="font-medium">{t("S3-compatible storage")}</h3>
        <span className={cn("rounded-full px-2.5 py-0.5 text-xs font-medium", enabled ? "bg-emerald-500/15 text-emerald-600 dark:text-emerald-400" : "bg-muted text-muted-foreground")}>{enabled ? t("Enabled") : t("Not configured")}</span>
      </div>
      <p className="text-sm text-muted-foreground">{t("Works with AWS S3, Cloudflare R2, MinIO and other S3-compatible services. Leave all fields empty to disable rehosting.")}</p>
      <div className="grid grid-cols-2 gap-4">
        {field("endpoint", t("Endpoint"), "https://<account>.r2.cloudflarestorage.com")}
        {field("region", t("Region"), "auto")}
        {field("bucket", t("Bucket"), "images")}
        {field("path_prefix", t("Path prefix (optional)"), "grouter")}
        {field("access_key_id", t("Access Key ID"), "AKIA…")}
        {field("secret_access_key", t("Secret Access Key"), secretSet ? t("Leave empty to keep current") : "••••••••", "password")}
      </div>
      {field("public_base_url", t("Public base URL"), "https://img.example.com")}
      <p className="text-xs text-muted-foreground">{t("The public origin serving the bucket (custom domain or CDN). Returned media URLs are public_base_url + object key.")}</p>
      {message && <p className={cn("break-all text-sm", message.kind === "ok" ? "text-emerald-600 dark:text-emerald-400" : "text-destructive")}>{message.text}</p>}
      <div className="flex gap-3">
        <Button onClick={save} disabled={saving}>{saving ? t("Saving…") : t("Save")}</Button>
        <Button variant="outline" onClick={test} disabled={testing || !enabled}>{testing ? t("Testing…") : t("Test upload")}</Button>
      </div>
    </div>}
  </div>
}

function AboutSettings() {
  const { t } = useI18n()
  return <div className="max-w-2xl space-y-6"><PageHeader title={t("About")} description={t("gRouter is a unified AI model gateway.")} /><div className="rounded-xl border bg-card p-5"><div className="flex items-center gap-3"><img src="/logo.svg" alt="gRouter" className="size-9" /><div><p className="font-semibold">gRouter</p><p className="text-sm text-muted-foreground">OpenAI-compatible model routing</p></div></div></div></div>
}
