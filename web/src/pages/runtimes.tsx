import { useCallback, useEffect, useMemo, useState } from "react"
import { ArrowRight, Boxes, Copy, Globe2, Loader2, Pencil, Plus, RefreshCw, Route as RouteIcon, Trash2, X } from "lucide-react"
import {
  createRuntimeProfile,
  createRuntimeRoute,
  deleteRuntimeProfile,
  deleteRuntimeRoute,
  listProviders,
  listRuntimeProfiles,
  listRuntimeRoutes,
  updateRuntimeProfile,
  updateRuntimeRoute,
  type Provider,
  type RuntimeProfile,
  type RuntimeProfileRequest,
  type RuntimeRoute,
  type RuntimeRouteRequest,
  type RuntimeType,
} from "@/lib/api"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { Textarea } from "@/components/ui/textarea"
import { useI18n } from "@/lib/i18n"
import { useToast } from "@/components/ui/toast"

type ProfileForm = {
  name: string; displayName: string; providerID: string; runtimeRef: string; defaultParams: string
  costRequest: string; costHour: string; enabled: boolean
}
type MemberForm = { profileID: string; priority: string; weight: string }
type RouteForm = {
  name: string; displayName: string; useMarkup: boolean; markup: string; priceRequest: string; priceHour: string
  enabled: boolean; members: MemberForm[]
}

const profileDefaults = (): ProfileForm => ({ name: "", displayName: "", providerID: "", runtimeRef: "", defaultParams: "{}", costRequest: "0", costHour: "0", enabled: true })
const routeDefaults = (type: RuntimeType): RouteForm => ({ name: `${type}-default`, displayName: "", useMarkup: true, markup: "1", priceRequest: "0", priceHour: "0", enabled: true, members: [] })
const runtimeProviderTypes: Record<RuntimeType, number[]> = { sandbox: [19, 20, 21], browser: [18] }
const usdToMicro = (value: string) => Math.max(0, Math.round((Number(value) || 0) * 1_000_000))
const hourlyUSDToMicroSecond = (value: string) => Math.max(0, Math.round((Number(value) || 0) * 1_000_000 / 3600))
const microToUSD = (value: number) => (value / 1_000_000).toFixed(value % 1_000_000 === 0 ? 0 : 4)
const microSecondToHourlyUSD = (value: number) => (value * 3600 / 1_000_000).toFixed(value === 0 ? 0 : 4)

export default function RuntimesPage() {
  const { t } = useI18n()
  const { toast } = useToast()
  const [type, setType] = useState<RuntimeType>("sandbox")
  const [providers, setProviders] = useState<Provider[]>([])
  const [profiles, setProfiles] = useState<RuntimeProfile[]>([])
  const [routes, setRoutes] = useState<RuntimeRoute[]>([])
  const [loading, setLoading] = useState(true)
  const [profileOpen, setProfileOpen] = useState(false)
  const [routeOpen, setRouteOpen] = useState(false)
  const [editingProfile, setEditingProfile] = useState<RuntimeProfile | null>(null)
  const [editingRoute, setEditingRoute] = useState<RuntimeRoute | null>(null)
  const [profileForm, setProfileForm] = useState<ProfileForm>(profileDefaults())
  const [routeForm, setRouteForm] = useState<RouteForm>(routeDefaults("sandbox"))
  const [saving, setSaving] = useState(false)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const [providerData, profileData, routeData] = await Promise.all([listProviders(), listRuntimeProfiles(), listRuntimeRoutes()])
      setProviders(providerData); setProfiles(profileData); setRoutes(routeData)
    } catch (error) {
      toast({ title: t("Failed to load runtimes"), description: error instanceof Error ? error.message : t("Unknown error"), variant: "destructive" })
    } finally { setLoading(false) }
  }, [t, toast])
  useEffect(() => { void load() }, [load])

  const visibleProfiles = profiles.filter(item => item.runtime_type === type)
  const visibleRoutes = routes.filter(item => item.runtime_type === type)
  const eligibleProviders = providers.filter(item => item.status === 1 && runtimeProviderTypes[type].includes(item.type))
  const activeProfiles = visibleProfiles.filter(item => item.status === 1)
  const providerName = (profile: RuntimeProfile) => profile.provider?.display_name || profile.provider?.name || `#${profile.provider_id}`
  const providerHint = useMemo(() => type === "sandbox" ? t("E2B uses a template ID; BoxLite uses an OCI image; Cloudflare Bridge uses its deployed image.") : t("Browserbase can optionally use a project ID as the runtime reference."), [t, type])

  const openNewProfile = () => {
    const next = profileDefaults()
    next.providerID = eligibleProviders[0] ? String(eligibleProviders[0].id) : ""
    setEditingProfile(null); setProfileForm(next); setProfileOpen(true)
  }
  const openEditProfile = (profile: RuntimeProfile) => {
    setEditingProfile(profile)
    setProfileForm({
      name: profile.name, displayName: profile.display_name || "", providerID: String(profile.provider_id), runtimeRef: profile.runtime_ref || "",
      defaultParams: profile.default_params || "{}", costRequest: microToUSD(profile.cost_micro_usd_per_request),
      costHour: microSecondToHourlyUSD(profile.cost_micro_usd_per_second), enabled: profile.status === 1,
    })
    setProfileOpen(true)
  }
  const saveProfile = async () => {
    if (!profileForm.name.trim() || !profileForm.providerID) {
      toast({ title: t("Name and provider are required"), variant: "destructive" }); return
    }
    try { JSON.parse(profileForm.defaultParams || "{}") } catch { toast({ title: t("Default parameters must be valid JSON"), variant: "destructive" }); return }
    const request: RuntimeProfileRequest = {
      name: profileForm.name.trim(), display_name: profileForm.displayName.trim(), runtime_type: type,
      provider_id: Number(profileForm.providerID), runtime_ref: profileForm.runtimeRef.trim(),
      capabilities: type === "sandbox" ? ["exec", "files", "processes", "ports"] : ["navigate", "observe", "act", "screenshot"],
      default_params: profileForm.defaultParams.trim() || "{}", cost_micro_usd_per_request: usdToMicro(profileForm.costRequest),
      cost_micro_usd_per_second: hourlyUSDToMicroSecond(profileForm.costHour), status: profileForm.enabled ? 1 : 0,
    }
    setSaving(true)
    try {
      if (editingProfile) await updateRuntimeProfile(editingProfile.id, request); else await createRuntimeProfile(request)
      toast({ title: editingProfile ? t("Runtime profile updated") : t("Runtime profile created") })
      setProfileOpen(false); await load()
    } catch (error) { toast({ title: t("Failed to save runtime profile"), description: error instanceof Error ? error.message : t("Unknown error"), variant: "destructive" }) }
    finally { setSaving(false) }
  }

  const openNewRoute = () => {
    const next = routeDefaults(type)
    if (activeProfiles[0]) next.members = [{ profileID: String(activeProfiles[0].id), priority: "0", weight: "1" }]
    setEditingRoute(null); setRouteForm(next); setRouteOpen(true)
  }
  const openEditRoute = (route: RuntimeRoute) => {
    setEditingRoute(route)
    setRouteForm({
      name: route.name, displayName: route.display_name || "", useMarkup: route.use_markup, markup: String((route.markup_bps || 10_000) / 10_000),
      priceRequest: microToUSD(route.price_micro_usd_per_request), priceHour: microSecondToHourlyUSD(route.price_micro_usd_per_second), enabled: route.status === 1,
      members: (route.members || []).map(member => ({ profileID: String(member.runtime_profile_id), priority: String(member.priority), weight: String(member.weight) })),
    })
    setRouteOpen(true)
  }
  const saveRoute = async () => {
    if (!routeForm.name.trim() || routeForm.members.length === 0 || routeForm.members.some(item => !item.profileID)) {
      toast({ title: t("Route name and at least one profile are required"), variant: "destructive" }); return
    }
    const request: RuntimeRouteRequest = {
      name: routeForm.name.trim(), display_name: routeForm.displayName.trim(), runtime_type: type,
      use_markup: routeForm.useMarkup, markup_bps: Math.max(1, Math.round((Number(routeForm.markup) || 1) * 10_000)),
      price_micro_usd_per_request: routeForm.useMarkup ? 0 : usdToMicro(routeForm.priceRequest),
      price_micro_usd_per_second: routeForm.useMarkup ? 0 : hourlyUSDToMicroSecond(routeForm.priceHour), status: routeForm.enabled ? 1 : 0,
      members: routeForm.members.map(item => ({ runtime_profile_id: Number(item.profileID), priority: Number(item.priority) || 0, weight: Math.max(1, Number(item.weight) || 1), status: 1 })),
    }
    setSaving(true)
    try {
      if (editingRoute) await updateRuntimeRoute(editingRoute.id, request); else await createRuntimeRoute(request)
      toast({ title: editingRoute ? t("Runtime route updated") : t("Runtime route created") })
      setRouteOpen(false); await load()
    } catch (error) { toast({ title: t("Failed to save runtime route"), description: error instanceof Error ? error.message : t("Unknown error"), variant: "destructive" }) }
    finally { setSaving(false) }
  }

  const removeProfile = async (profile: RuntimeProfile) => {
    if (!window.confirm(t('Delete runtime profile "{name}"?', { name: profile.name }))) return
    try { await deleteRuntimeProfile(profile.id); await load() } catch (error) { toast({ title: t("Failed to delete runtime profile"), description: error instanceof Error ? error.message : t("Unknown error"), variant: "destructive" }) }
  }
  const removeRoute = async (route: RuntimeRoute) => {
    if (!window.confirm(t('Delete runtime route "{name}"?', { name: route.name }))) return
    try { await deleteRuntimeRoute(route.id); await load() } catch (error) { toast({ title: t("Failed to delete runtime route"), description: error instanceof Error ? error.message : t("Unknown error"), variant: "destructive" }) }
  }
  const copyRoute = async (name: string) => { await navigator.clipboard.writeText(name); toast({ title: t("Route name copied") }) }

  return <div className="space-y-6">
    <div className="flex items-end justify-between gap-4">
      <div><h1 className="text-2xl font-bold tracking-tight">{t("Runtimes")}</h1><p className="text-muted-foreground">{t("Manage cloud sandboxes and browsers separately from models.")}</p></div>
      <Button variant="outline" onClick={() => void load()} disabled={loading}><RefreshCw className={`mr-2 size-4 ${loading ? "animate-spin" : ""}`} />{t("Refresh")}</Button>
    </div>

    <div className="grid overflow-hidden rounded-xl border bg-card sm:grid-cols-[1fr_auto_1fr_auto_1fr]">
      <div className="p-4"><RouteIcon className="mb-3 size-5 text-primary"/><p className="text-xs font-medium uppercase tracking-[.16em] text-muted-foreground">{t("Route")}</p><p className="mt-1 font-medium">{t("Balance on create")}</p></div>
      <div className="hidden items-center text-muted-foreground sm:flex"><ArrowRight className="size-4"/></div>
      <div className="border-y p-4 sm:border-x sm:border-y-0"><Boxes className="mb-3 size-5 text-primary"/><p className="text-xs font-medium uppercase tracking-[.16em] text-muted-foreground">{t("Session")}</p><p className="mt-1 font-medium">{t("Pin one provider")}</p></div>
      <div className="hidden items-center text-muted-foreground sm:flex"><ArrowRight className="size-4"/></div>
      <div className="p-4"><Globe2 className="mb-3 size-5 text-primary"/><p className="text-xs font-medium uppercase tracking-[.16em] text-muted-foreground">{t("Agent")}</p><p className="mt-1 font-medium">{t("Call through /mcp")}</p></div>
    </div>

    <div className="inline-flex rounded-lg border bg-muted/40 p-1">
      {(["sandbox", "browser"] as RuntimeType[]).map(item => <button key={item} onClick={() => setType(item)} className={`rounded-md px-4 py-1.5 text-sm font-medium transition-colors ${type === item ? "bg-background text-foreground shadow-sm" : "text-muted-foreground hover:text-foreground"}`}>{item === "sandbox" ? t("Sandboxes") : t("Browsers")}</button>)}
    </div>

    <section className="space-y-3">
      <div className="flex items-center justify-between"><div><h2 className="text-lg font-semibold">{t("Runtime profiles")}</h2><p className="text-sm text-muted-foreground">{t("One profile binds a provider account to a template and cost price.")}</p></div><Button onClick={openNewProfile} disabled={!eligibleProviders.length}><Plus className="mr-2 size-4"/>{t("Add profile")}</Button></div>
      {!eligibleProviders.length && <div className="rounded-lg border border-dashed p-4 text-sm text-muted-foreground">{t("Add an eligible provider first: E2B, Cloudflare Sandbox, BoxLite Server, or Browserbase.")}</div>}
      <div className="data-panel"><Table><TableHeader><TableRow><TableHead>{t("Profile")}</TableHead><TableHead>{t("Provider")}</TableHead><TableHead>{t("Template / reference")}</TableHead><TableHead>{t("Provider cost")}</TableHead><TableHead>{t("Status")}</TableHead><TableHead className="w-24"/></TableRow></TableHeader>
        <TableBody>{loading ? <TableRow><TableCell colSpan={6} className="h-24 text-center text-muted-foreground">{t("Loading…")}</TableCell></TableRow> : visibleProfiles.length === 0 ? <TableRow><TableCell colSpan={6} className="h-28 text-center text-muted-foreground">{t("No runtime profiles yet.")}</TableCell></TableRow> : visibleProfiles.map(profile => <TableRow key={profile.id}>
          <TableCell><div className="font-mono text-sm font-semibold">{profile.name}</div><div className="text-xs text-muted-foreground">{profile.display_name}</div></TableCell>
          <TableCell>{providerName(profile)}</TableCell><TableCell className="font-mono text-xs text-muted-foreground">{profile.runtime_ref || t("Provider default")}</TableCell>
          <TableCell className="tabular-nums">${microToUSD(profile.cost_micro_usd_per_request)} / {t("request")} · ${microSecondToHourlyUSD(profile.cost_micro_usd_per_second)} / h</TableCell>
          <TableCell><Badge variant={profile.status === 1 ? "default" : "secondary"}>{profile.status === 1 ? t("Enabled") : t("Disabled")}</Badge></TableCell>
          <TableCell><div className="flex justify-end"><Button variant="ghost" size="icon" onClick={() => openEditProfile(profile)}><Pencil className="size-4"/></Button><Button variant="ghost" size="icon" onClick={() => void removeProfile(profile)}><Trash2 className="size-4 text-muted-foreground"/></Button></div></TableCell>
        </TableRow>)}</TableBody></Table></div>
    </section>

    <section className="space-y-3">
      <div className="flex items-center justify-between"><div><h2 className="text-lg font-semibold">{t("Runtime routes")}</h2><p className="text-sm text-muted-foreground">{t("Priority controls failover; weight balances profiles at the same priority.")}</p></div><Button onClick={openNewRoute} disabled={!activeProfiles.length}><Plus className="mr-2 size-4"/>{t("Add route")}</Button></div>
      <div className="data-panel"><Table><TableHeader><TableRow><TableHead>{t("Public route")}</TableHead><TableHead>{t("Caller price")}</TableHead><TableHead>{t("Members")}</TableHead><TableHead>{t("Status")}</TableHead><TableHead className="w-24"/></TableRow></TableHeader>
        <TableBody>{visibleRoutes.length === 0 ? <TableRow><TableCell colSpan={5} className="h-28 text-center text-muted-foreground">{t("No runtime routes yet.")}</TableCell></TableRow> : visibleRoutes.map(route => <TableRow key={route.id}>
          <TableCell><div className="flex items-center gap-2"><span className="font-mono text-sm font-semibold">{route.name}</span><button onClick={() => void copyRoute(route.name)} className="text-muted-foreground hover:text-foreground"><Copy className="size-3.5"/></button></div><div className="text-xs text-muted-foreground">{route.display_name}</div></TableCell>
          <TableCell>{route.use_markup ? `${((route.markup_bps || 10_000) / 10_000).toFixed(2)}× ${t("provider cost")}` : `$${microToUSD(route.price_micro_usd_per_request)} / ${t("request")} · $${microSecondToHourlyUSD(route.price_micro_usd_per_second)} / h`}</TableCell>
          <TableCell><div className="flex flex-wrap gap-1">{route.members.map(member => <Badge key={member.id} variant="outline" className="font-mono text-[11px]">{member.runtime_profile?.name} · P{member.priority} W{member.weight}</Badge>)}</div></TableCell>
          <TableCell><Badge variant={route.status === 1 ? "default" : "secondary"}>{route.status === 1 ? t("Enabled") : t("Disabled")}</Badge></TableCell>
          <TableCell><div className="flex justify-end"><Button variant="ghost" size="icon" onClick={() => openEditRoute(route)}><Pencil className="size-4"/></Button><Button variant="ghost" size="icon" onClick={() => void removeRoute(route)}><Trash2 className="size-4 text-muted-foreground"/></Button></div></TableCell>
        </TableRow>)}</TableBody></Table></div>
    </section>

    <Dialog open={profileOpen} onOpenChange={setProfileOpen}><DialogContent className="sm:max-w-2xl"><DialogHeader><DialogTitle>{editingProfile ? t("Edit runtime profile") : t("Add runtime profile")}</DialogTitle><DialogDescription>{providerHint}</DialogDescription></DialogHeader>
      <div className="grid gap-4 py-2"><div className="grid gap-4 sm:grid-cols-2"><div className="grid gap-2"><Label>{t("Name")}</Label><Input value={profileForm.name} onChange={event => setProfileForm(form => ({...form, name:event.target.value}))} placeholder={type === "sandbox" ? "e2b-node" : "browserbase-main"}/></div><div className="grid gap-2"><Label>{t("Display name")} <span className="font-normal text-muted-foreground">({t("optional")})</span></Label><Input value={profileForm.displayName} onChange={event => setProfileForm(form => ({...form, displayName:event.target.value}))}/></div></div>
      <div className="grid gap-2"><Label>{t("Provider")}</Label><Select value={profileForm.providerID} onValueChange={value => setProfileForm(form => ({...form, providerID:String(value)}))} items={eligibleProviders.map(item => ({value:String(item.id), label:item.display_name || item.name}))}><SelectTrigger className="w-full"><SelectValue/></SelectTrigger><SelectContent>{eligibleProviders.map(item => <SelectItem key={item.id} value={String(item.id)}>{item.display_name || item.name}</SelectItem>)}</SelectContent></Select></div>
      <div className="grid gap-2"><Label>{t("Template / reference")} <span className="font-normal text-muted-foreground">({t("optional")})</span></Label><Input value={profileForm.runtimeRef} onChange={event => setProfileForm(form => ({...form, runtimeRef:event.target.value}))} placeholder={type === "sandbox" ? "base or node:22-bookworm-slim" : "Browserbase project ID"}/></div>
      <div className="grid gap-2"><Label>{t("Default parameters (JSON)")}</Label><Textarea className="min-h-28 font-mono text-xs" value={profileForm.defaultParams} onChange={event => setProfileForm(form => ({...form, defaultParams:event.target.value}))}/></div>
      <div className="grid gap-4 sm:grid-cols-2"><div className="grid gap-2"><Label>{t("Provider cost / request (USD)")}</Label><Input type="number" min="0" step="0.0001" value={profileForm.costRequest} onChange={event => setProfileForm(form => ({...form, costRequest:event.target.value}))}/></div><div className="grid gap-2"><Label>{t("Provider cost / hour (USD)")}</Label><Input type="number" min="0" step="0.0001" value={profileForm.costHour} onChange={event => setProfileForm(form => ({...form, costHour:event.target.value}))}/></div></div>
      <div className="flex items-center justify-between rounded-lg border p-3"><Label>{t("Enabled")}</Label><Switch checked={profileForm.enabled} onCheckedChange={value => setProfileForm(form => ({...form, enabled:value}))}/></div></div>
      <DialogFooter><Button variant="outline" onClick={() => setProfileOpen(false)}>{t("Cancel")}</Button><Button onClick={() => void saveProfile()} disabled={saving}>{saving && <Loader2 className="mr-2 size-4 animate-spin"/>}{t("Save profile")}</Button></DialogFooter></DialogContent></Dialog>

    <Dialog open={routeOpen} onOpenChange={setRouteOpen}><DialogContent className="sm:max-w-3xl"><DialogHeader><DialogTitle>{editingRoute ? t("Edit runtime route") : t("Add runtime route")}</DialogTitle><DialogDescription>{t("Provider selection happens only when a session is created. Every later call remains pinned.")}</DialogDescription></DialogHeader>
      <div className="grid gap-4 py-2"><div className="grid gap-4 sm:grid-cols-2"><div className="grid gap-2"><Label>{t("Public route")}</Label><Input value={routeForm.name} onChange={event => setRouteForm(form => ({...form, name:event.target.value}))}/></div><div className="grid gap-2"><Label>{t("Display name")} <span className="font-normal text-muted-foreground">({t("optional")})</span></Label><Input value={routeForm.displayName} onChange={event => setRouteForm(form => ({...form, displayName:event.target.value}))}/></div></div>
      <div className="grid gap-2"><Label>{t("Caller pricing")}</Label><div className="inline-flex w-fit rounded-lg border bg-muted/30 p-1"><button onClick={() => setRouteForm(form => ({...form, useMarkup:true}))} className={`rounded-md px-3 py-1.5 text-sm ${routeForm.useMarkup ? "bg-background shadow-sm" : "text-muted-foreground"}`}>{t("Cost markup")}</button><button onClick={() => setRouteForm(form => ({...form, useMarkup:false}))} className={`rounded-md px-3 py-1.5 text-sm ${!routeForm.useMarkup ? "bg-background shadow-sm" : "text-muted-foreground"}`}>{t("Fixed price")}</button></div></div>
      {routeForm.useMarkup ? <div className="grid gap-2"><Label>{t("Markup multiplier")}</Label><Input type="number" min="0.0001" step="0.01" value={routeForm.markup} onChange={event => setRouteForm(form => ({...form, markup:event.target.value}))}/></div> : <div className="grid gap-4 sm:grid-cols-2"><div className="grid gap-2"><Label>{t("Price / request (USD)")}</Label><Input type="number" min="0" step="0.0001" value={routeForm.priceRequest} onChange={event => setRouteForm(form => ({...form, priceRequest:event.target.value}))}/></div><div className="grid gap-2"><Label>{t("Price / hour (USD)")}</Label><Input type="number" min="0" step="0.0001" value={routeForm.priceHour} onChange={event => setRouteForm(form => ({...form, priceHour:event.target.value}))}/></div></div>}
      <div className="grid gap-2"><div className="flex items-center justify-between"><Label>{t("Profiles")}</Label><Button variant="outline" size="sm" onClick={() => setRouteForm(form => ({...form, members:[...form.members, {profileID:String(activeProfiles[0]?.id || ""), priority:"0", weight:"1"}]}))}><Plus className="mr-1 size-3.5"/>{t("Add member")}</Button></div>
        {routeForm.members.map((member, index) => <div key={index} className="grid grid-cols-[1fr_90px_90px_32px] items-end gap-2"><div className="grid gap-1"><span className="text-xs text-muted-foreground">{t("Profile")}</span><Select value={member.profileID} onValueChange={value => setRouteForm(form => ({...form, members:form.members.map((item, i) => i === index ? {...item, profileID:String(value)} : item)}))} items={activeProfiles.map(item => ({value:String(item.id), label:item.name}))}><SelectTrigger className="w-full"><SelectValue/></SelectTrigger><SelectContent>{activeProfiles.map(item => <SelectItem key={item.id} value={String(item.id)}>{item.name} · {providerName(item)}</SelectItem>)}</SelectContent></Select></div><div className="grid gap-1"><span className="text-xs text-muted-foreground">{t("Priority")}</span><Input type="number" value={member.priority} onChange={event => setRouteForm(form => ({...form, members:form.members.map((item, i) => i === index ? {...item, priority:event.target.value} : item)}))}/></div><div className="grid gap-1"><span className="text-xs text-muted-foreground">{t("Weight")}</span><Input type="number" min="1" value={member.weight} onChange={event => setRouteForm(form => ({...form, members:form.members.map((item, i) => i === index ? {...item, weight:event.target.value} : item)}))}/></div><Button variant="ghost" size="icon" onClick={() => setRouteForm(form => ({...form, members:form.members.filter((_, i) => i !== index)}))}><X className="size-4"/></Button></div>)}
        <p className="text-xs text-muted-foreground">{t("Same priority uses weighted load balancing. Lower priority is tried only after the higher tier fails.")}</p></div>
      <div className="flex items-center justify-between rounded-lg border p-3"><Label>{t("Enabled")}</Label><Switch checked={routeForm.enabled} onCheckedChange={value => setRouteForm(form => ({...form, enabled:value}))}/></div></div>
      <DialogFooter><Button variant="outline" onClick={() => setRouteOpen(false)}>{t("Cancel")}</Button><Button onClick={() => void saveRoute()} disabled={saving}>{saving && <Loader2 className="mr-2 size-4 animate-spin"/>}{t("Save route")}</Button></DialogFooter></DialogContent></Dialog>
  </div>
}
