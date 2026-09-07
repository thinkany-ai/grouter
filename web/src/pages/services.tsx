import { useCallback, useEffect, useMemo, useState } from "react"
import { Check, Copy, Pencil, Plus, RefreshCw, Route as RouteIcon, ServerCog, Trash2, X } from "lucide-react"
import {
  createService,
  createServiceRoute,
  deleteService,
  deleteServiceRoute,
  listServiceRoutes,
  listServices,
  updateService,
  updateServiceRoute,
  type Service,
  type ServiceRequest,
  type ServiceRoute,
  type ServiceRouteRequest,
  type ServiceType,
} from "@/lib/api"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { useToast } from "@/components/ui/toast"
import { useI18n } from "@/lib/i18n"

type PageTab = "services" | "routes"
type ServiceForm = { name: string; service_type: ServiceType; adapter: string; base_url: string; key: string; enabled: boolean }
type MemberForm = { service_id: string; priority: string; weight: string }
type RouteForm = { name: string; service_type: ServiceType; enabled: boolean; members: MemberForm[] }

const SERVICE_TYPES: Array<{ value: ServiceType; label: string; description: string }> = [
  { value: "mcp", label: "MCP server", description: "Forward calls to any Streamable HTTP MCP server." },
  { value: "web", label: "Web tools", description: "Search and fetch through a hosted web-data API." },
  { value: "sandbox", label: "Cloud sandbox", description: "Run code and files in an isolated cloud environment." },
  { value: "browser", label: "Browser automation", description: "Create stateful remote browsers for navigation and screenshots." },
]

const ADAPTERS: Record<ServiceType, Array<{ value: string; label: string; baseURL: string }>> = {
  mcp: [{ value: "mcp", label: "MCP · Streamable HTTP", baseURL: "" }],
  web: [
    { value: "tavily", label: "Tavily", baseURL: "https://api.tavily.com" },
    { value: "exa", label: "Exa", baseURL: "https://api.exa.ai" },
    { value: "searxng", label: "SearXNG", baseURL: "" },
  ],
  sandbox: [
    { value: "e2b", label: "E2B", baseURL: "https://api.e2b.app" },
    { value: "cloudflare", label: "Cloudflare Sandbox", baseURL: "" },
    { value: "boxlite", label: "BoxLite", baseURL: "" },
  ],
  browser: [{ value: "browserbase", label: "Browserbase", baseURL: "https://api.browserbase.com" }],
}

const initialServiceForm = (): ServiceForm => ({ name: "", service_type: "mcp", adapter: "mcp", base_url: "", key: "", enabled: true })
const initialRouteForm = (): RouteForm => ({ name: "", service_type: "mcp", enabled: true, members: [{ service_id: "", priority: "0", weight: "1" }] })
const typeLabel = (value: string) => SERVICE_TYPES.find(item => item.value === value)?.label ?? value
const adapterLabel = (type: ServiceType, value: string) => ADAPTERS[type]?.find(item => item.value === value)?.label ?? value

export default function ServicesPage() {
  const { t } = useI18n()
  const { toast } = useToast()
  const [tab, setTab] = useState<PageTab>("services")
  const [services, setServices] = useState<Service[]>([])
  const [routes, setRoutes] = useState<ServiceRoute[]>([])
  const [loading, setLoading] = useState(true)
  const [serviceOpen, setServiceOpen] = useState(false)
  const [routeOpen, setRouteOpen] = useState(false)
  const [editingService, setEditingService] = useState<Service | null>(null)
  const [editingRoute, setEditingRoute] = useState<ServiceRoute | null>(null)
  const [serviceForm, setServiceForm] = useState<ServiceForm>(initialServiceForm)
  const [routeForm, setRouteForm] = useState<RouteForm>(initialRouteForm)
  const [saving, setSaving] = useState(false)
  const [deleteServiceTarget, setDeleteServiceTarget] = useState<Service | null>(null)
  const [deleteRouteTarget, setDeleteRouteTarget] = useState<ServiceRoute | null>(null)
  const [copied, setCopied] = useState<string | null>(null)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const [serviceRows, routeRows] = await Promise.all([listServices(), listServiceRoutes()])
      setServices(serviceRows)
      setRoutes(routeRows)
    } catch (error) {
      toast({ title: t("Failed to load services"), description: error instanceof Error ? error.message : t("Unknown error"), variant: "destructive" })
    } finally {
      setLoading(false)
    }
  }, [t, toast])

  useEffect(() => {
    const handle = window.setTimeout(() => { void load() }, 0)
    return () => window.clearTimeout(handle)
  }, [load])

  const servicesForRoute = useMemo(() => services.filter(service => service.service_type === routeForm.service_type), [services, routeForm.service_type])

  const copyName = async (name: string) => {
    try {
      await navigator.clipboard.writeText(name)
      setCopied(name)
      setTimeout(() => setCopied(current => current === name ? null : current), 1500)
    } catch {
      toast({ title: t("Copy failed"), variant: "destructive" })
    }
  }

  const startCreateService = () => {
    setEditingService(null)
    setServiceForm(initialServiceForm())
    setServiceOpen(true)
  }

  const startEditService = (service: Service) => {
    setEditingService(service)
    setServiceForm({ name: service.name, service_type: service.service_type, adapter: service.adapter, base_url: service.base_url, key: "", enabled: service.status === 1 })
    setServiceOpen(true)
  }

  const changeServiceType = (serviceType: ServiceType) => {
    const adapter = ADAPTERS[serviceType][0]
    setServiceForm(form => ({ ...form, service_type: serviceType, adapter: adapter.value, base_url: adapter.baseURL }))
  }

  const changeAdapter = (adapterValue: string) => {
    const adapter = ADAPTERS[serviceForm.service_type].find(item => item.value === adapterValue)
    setServiceForm(form => ({ ...form, adapter: adapterValue, base_url: adapter?.baseURL ?? form.base_url }))
  }

  const saveService = async () => {
    if (!serviceForm.name.trim() || !serviceForm.base_url.trim()) {
      toast({ title: t("Name and address are required"), variant: "destructive" })
      return
    }
    const payload: ServiceRequest = {
      name: serviceForm.name.trim(), service_type: serviceForm.service_type, adapter: serviceForm.adapter,
      base_url: serviceForm.base_url.trim(), status: serviceForm.enabled ? 1 : 0,
      ...(!editingService || serviceForm.key ? { key: serviceForm.key } : {}),
    }
    setSaving(true)
    try {
      if (editingService) await updateService(editingService.id, payload)
      else await createService(payload)
      setServiceOpen(false)
      await load()
      toast({ title: editingService ? t("Service updated") : t("Service added") })
    } catch (error) {
      toast({ title: t("Failed to save service"), description: error instanceof Error ? error.message : t("Unknown error"), variant: "destructive" })
    } finally {
      setSaving(false)
    }
  }

  const toggleService = async (service: Service) => {
    try {
      await updateService(service.id, { name: service.name, service_type: service.service_type, adapter: service.adapter, base_url: service.base_url, status: service.status === 1 ? 0 : 1 })
      await load()
    } catch (error) {
      toast({ title: t("Failed to update status"), description: error instanceof Error ? error.message : t("Unknown error"), variant: "destructive" })
    }
  }

  const startCreateRoute = () => {
    setEditingRoute(null)
    setRouteForm(initialRouteForm())
    setRouteOpen(true)
  }

  const startEditRoute = (route: ServiceRoute) => {
    setEditingRoute(route)
    setRouteForm({
      name: route.name, service_type: route.service_type, enabled: route.status === 1,
      members: route.members.map(member => ({ service_id: String(member.service_id), priority: String(member.priority), weight: String(member.weight) })),
    })
    setRouteOpen(true)
  }

  const changeRouteType = (serviceType: ServiceType) => {
    setRouteForm(form => ({ ...form, service_type: serviceType, members: [{ service_id: "", priority: "0", weight: "1" }] }))
  }

  const setMember = (index: number, patch: Partial<MemberForm>) => setRouteForm(form => ({ ...form, members: form.members.map((member, memberIndex) => memberIndex === index ? { ...member, ...patch } : member) }))
  const addMember = () => setRouteForm(form => ({ ...form, members: [...form.members, { service_id: "", priority: "0", weight: "1" }] }))
  const removeMember = (index: number) => setRouteForm(form => ({ ...form, members: form.members.filter((_, memberIndex) => memberIndex !== index) }))

  const saveRoute = async () => {
    const ids = routeForm.members.map(member => Number(member.service_id)).filter(Boolean)
    if (!routeForm.name.trim() || ids.length !== routeForm.members.length || ids.length === 0 || new Set(ids).size !== ids.length) {
      toast({ title: t("Enter a route name and select each service once"), variant: "destructive" })
      return
    }
    const payload: ServiceRouteRequest = {
      name: routeForm.name.trim(), service_type: routeForm.service_type, status: routeForm.enabled ? 1 : 0,
      members: routeForm.members.map(member => ({ service_id: Number(member.service_id), priority: Number(member.priority) || 0, weight: Math.max(1, Number(member.weight) || 1), status: 1 })),
    }
    setSaving(true)
    try {
      if (editingRoute) await updateServiceRoute(editingRoute.id, payload)
      else await createServiceRoute(payload)
      setRouteOpen(false)
      await load()
      toast({ title: editingRoute ? t("Service route updated") : t("Service route added") })
    } catch (error) {
      toast({ title: t("Failed to save service route"), description: error instanceof Error ? error.message : t("Unknown error"), variant: "destructive" })
    } finally {
      setSaving(false)
    }
  }

  const confirmDeleteService = async () => {
    if (!deleteServiceTarget) return
    setSaving(true)
    try { await deleteService(deleteServiceTarget.id); setDeleteServiceTarget(null); await load() }
    catch (error) { toast({ title: t("Failed to delete service"), description: error instanceof Error ? error.message : t("Unknown error"), variant: "destructive" }) }
    finally { setSaving(false) }
  }

  const confirmDeleteRoute = async () => {
    if (!deleteRouteTarget) return
    setSaving(true)
    try { await deleteServiceRoute(deleteRouteTarget.id); setDeleteRouteTarget(null); await load() }
    catch (error) { toast({ title: t("Failed to delete service route"), description: error instanceof Error ? error.message : t("Unknown error"), variant: "destructive" }) }
    finally { setSaving(false) }
  }

  return <div className="space-y-6">
    <div className="flex items-end justify-between gap-4">
      <div>
        <h1 className="text-2xl font-bold tracking-tight">{t("Services")}</h1>
        <p className="text-muted-foreground">{t("Connect agent tools and cloud runtimes directly, then route across equivalent services.")}</p>
      </div>
      <div className="flex items-center gap-2">
        <Button variant="outline" size="icon" onClick={() => void load()} disabled={loading} title={t("Refresh")}><RefreshCw className={`h-4 w-4 ${loading ? "animate-spin" : ""}`} /></Button>
        <Button onClick={tab === "services" ? startCreateService : startCreateRoute}><Plus className="mr-2 h-4 w-4" />{t(tab === "services" ? "Add Service" : "Add Service Route")}</Button>
      </div>
    </div>

    <div className="inline-flex rounded-lg border bg-muted/50 p-1">
      <button type="button" onClick={() => setTab("services")} className={`flex items-center gap-2 rounded-md px-4 py-2 text-sm font-medium transition-colors ${tab === "services" ? "bg-background text-foreground shadow-sm" : "text-muted-foreground hover:text-foreground"}`}><ServerCog className="h-4 w-4" />{t("Services")}</button>
      <button type="button" onClick={() => setTab("routes")} className={`flex items-center gap-2 rounded-md px-4 py-2 text-sm font-medium transition-colors ${tab === "routes" ? "bg-background text-foreground shadow-sm" : "text-muted-foreground hover:text-foreground"}`}><RouteIcon className="h-4 w-4" />{t("Service Routes")}</button>
    </div>

    {tab === "services" ? <div className="data-panel"><Table>
      <TableHeader><TableRow><TableHead>{t("Name")}</TableHead><TableHead>{t("Service Type")}</TableHead><TableHead>{t("Implementation")}</TableHead><TableHead>{t("Address")}</TableHead><TableHead>{t("API Key")}</TableHead><TableHead>{t("Status")}</TableHead><TableHead className="w-24" /></TableRow></TableHeader>
      <TableBody>{loading ? <TableRow><TableCell colSpan={7} className="h-28 text-center text-muted-foreground">{t("Loading services…")}</TableCell></TableRow> : services.length === 0 ? <TableRow><TableCell colSpan={7} className="h-32 text-center text-muted-foreground">{t("No services yet. Add an MCP server, web tool, sandbox, or browser service.")}</TableCell></TableRow> : services.map(service => <TableRow key={service.id}>
        <TableCell><div className="flex items-center gap-2"><span className="font-mono font-semibold">{service.name}</span><button type="button" onClick={() => void copyName(service.name)} className="text-muted-foreground hover:text-foreground">{copied === service.name ? <Check className="h-3.5 w-3.5 text-emerald-600" /> : <Copy className="h-3.5 w-3.5" />}</button></div></TableCell>
        <TableCell><Badge variant="secondary">{t(typeLabel(service.service_type))}</Badge></TableCell>
        <TableCell>{adapterLabel(service.service_type, service.adapter)}</TableCell>
        <TableCell><span className="block max-w-72 truncate font-mono text-xs text-muted-foreground" title={service.base_url}>{service.base_url}</span></TableCell>
        <TableCell>{service.has_key ? t("Configured") : t("None")}</TableCell>
        <TableCell><button type="button" onClick={() => void toggleService(service)}><Badge className={service.status === 1 ? "border-green-500/25 bg-green-500/15 text-green-700" : "border-gray-500/25 bg-gray-500/15 text-gray-500"}>{t(service.status === 1 ? "Enabled" : "Disabled")}</Badge></button></TableCell>
        <TableCell><div className="flex justify-end gap-1"><Button variant="ghost" size="icon" onClick={() => startEditService(service)}><Pencil className="h-4 w-4" /></Button><Button variant="ghost" size="icon" onClick={() => setDeleteServiceTarget(service)}><Trash2 className="h-4 w-4 text-destructive" /></Button></div></TableCell>
      </TableRow>)}</TableBody>
    </Table></div> : <div className="data-panel"><Table>
      <TableHeader><TableRow><TableHead>{t("Route Name")}</TableHead><TableHead>{t("Service Type")}</TableHead><TableHead>{t("Members")}</TableHead><TableHead>{t("Routing Policy")}</TableHead><TableHead>{t("Status")}</TableHead><TableHead className="w-24" /></TableRow></TableHeader>
      <TableBody>{loading ? <TableRow><TableCell colSpan={6} className="h-28 text-center text-muted-foreground">{t("Loading service routes…")}</TableCell></TableRow> : routes.length === 0 ? <TableRow><TableCell colSpan={6} className="h-32 text-center text-muted-foreground">{t("No service routes yet. Add one to enable load balancing and failover.")}</TableCell></TableRow> : routes.map(route => <TableRow key={route.id}>
        <TableCell><div className="flex items-center gap-2"><span className="font-mono font-semibold">{route.name}</span><button type="button" onClick={() => void copyName(route.name)} className="text-muted-foreground hover:text-foreground">{copied === route.name ? <Check className="h-3.5 w-3.5 text-emerald-600" /> : <Copy className="h-3.5 w-3.5" />}</button></div></TableCell>
        <TableCell><Badge variant="secondary">{t(typeLabel(route.service_type))}</Badge></TableCell>
        <TableCell>{route.members.map(member => member.service.name).join(", ")}</TableCell>
        <TableCell className="text-xs text-muted-foreground">{t("Higher priority first; weight balances peers")}</TableCell>
        <TableCell><Badge className={route.status === 1 ? "border-green-500/25 bg-green-500/15 text-green-700" : "border-gray-500/25 bg-gray-500/15 text-gray-500"}>{t(route.status === 1 ? "Enabled" : "Disabled")}</Badge></TableCell>
        <TableCell><div className="flex justify-end gap-1"><Button variant="ghost" size="icon" onClick={() => startEditRoute(route)}><Pencil className="h-4 w-4" /></Button><Button variant="ghost" size="icon" onClick={() => setDeleteRouteTarget(route)}><Trash2 className="h-4 w-4 text-destructive" /></Button></div></TableCell>
      </TableRow>)}</TableBody>
    </Table></div>}

    <Dialog open={serviceOpen} onOpenChange={setServiceOpen}><DialogContent className="sm:max-w-2xl"><DialogHeader><DialogTitle>{t(editingService ? "Edit Service" : "Add Service")}</DialogTitle><DialogDescription>{t("A service is a direct remote endpoint. It does not belong to a model provider.")}</DialogDescription></DialogHeader>
      <div className="grid gap-4 py-2">
        <div className="grid gap-2"><Label htmlFor="service-name">{t("Name")}</Label><Input id="service-name" value={serviceForm.name} onChange={event => setServiceForm(form => ({ ...form, name: event.target.value }))} placeholder="team-search" /></div>
        <div className="grid grid-cols-2 gap-4">
          <div className="grid gap-2"><Label>{t("Service Type")}</Label><Select value={serviceForm.service_type} onValueChange={value => changeServiceType(String(value) as ServiceType)} items={SERVICE_TYPES.map(item => ({ value: item.value, label: t(item.label) }))}><SelectTrigger className="w-full"><SelectValue /></SelectTrigger><SelectContent>{SERVICE_TYPES.map(item => <SelectItem key={item.value} value={item.value}>{t(item.label)}</SelectItem>)}</SelectContent></Select><p className="text-xs text-muted-foreground">{t(SERVICE_TYPES.find(item => item.value === serviceForm.service_type)?.description ?? "")}</p></div>
          <div className="grid gap-2"><Label>{t("Implementation")}</Label><Select value={serviceForm.adapter} onValueChange={value => changeAdapter(String(value))} items={ADAPTERS[serviceForm.service_type]}><SelectTrigger className="w-full"><SelectValue /></SelectTrigger><SelectContent>{ADAPTERS[serviceForm.service_type].map(item => <SelectItem key={item.value} value={item.value}>{item.label}</SelectItem>)}</SelectContent></Select><p className="text-xs text-muted-foreground">{t("Selects the wire protocol adapter used for this endpoint.")}</p></div>
        </div>
        <div className="grid gap-2"><Label htmlFor="service-url">{t("Address")}</Label><Input id="service-url" value={serviceForm.base_url} onChange={event => setServiceForm(form => ({ ...form, base_url: event.target.value }))} placeholder={serviceForm.service_type === "mcp" ? "https://tools.example.com/mcp" : "https://api.example.com"} /><p className="text-xs text-muted-foreground">{t("Use the full MCP endpoint for MCP servers; use the API base URL for other services.")}</p></div>
        <div className="grid gap-2"><Label htmlFor="service-key">{t("API Key")} <span className="font-normal text-muted-foreground">({t("optional")})</span></Label><Input id="service-key" type="password" value={serviceForm.key} onChange={event => setServiceForm(form => ({ ...form, key: event.target.value }))} placeholder={editingService?.has_key ? t("Leave empty to keep current") : t("Optional bearer token")} /></div>
        <div className="flex items-center justify-between rounded-lg border p-3"><div><div className="text-sm font-medium">{t("Enabled")}</div><div className="text-xs text-muted-foreground">{t("Disabled services are never selected by a route.")}</div></div><Switch checked={serviceForm.enabled} onCheckedChange={checked => setServiceForm(form => ({ ...form, enabled: checked }))} /></div>
      </div><DialogFooter><Button variant="outline" onClick={() => setServiceOpen(false)}>{t("Cancel")}</Button><Button onClick={() => void saveService()} disabled={saving}>{t(saving ? "Saving…" : "Save")}</Button></DialogFooter>
    </DialogContent></Dialog>

    <Dialog open={routeOpen} onOpenChange={setRouteOpen}><DialogContent className="sm:max-w-3xl"><DialogHeader><DialogTitle>{t(editingRoute ? "Edit Service Route" : "Add Service Route")}</DialogTitle><DialogDescription>{t("A route combines services of one type. Higher priority wins; weight distributes requests within the same priority.")}</DialogDescription></DialogHeader>
      <div className="grid gap-4 py-2">
        <div className="grid grid-cols-2 gap-4"><div className="grid gap-2"><Label>{t("Route Name")}</Label><Input value={routeForm.name} onChange={event => setRouteForm(form => ({ ...form, name: event.target.value }))} placeholder="web-search" /></div><div className="grid gap-2"><Label>{t("Service Type")}</Label><Select value={routeForm.service_type} onValueChange={value => changeRouteType(String(value) as ServiceType)} items={SERVICE_TYPES.map(item => ({ value: item.value, label: t(item.label) }))}><SelectTrigger className="w-full"><SelectValue /></SelectTrigger><SelectContent>{SERVICE_TYPES.map(item => <SelectItem key={item.value} value={item.value}>{t(item.label)}</SelectItem>)}</SelectContent></Select></div></div>
        <div className="rounded-xl border"><div className="flex items-center justify-between border-b px-4 py-3"><div><div className="text-sm font-medium">{t("Route Members")}</div><div className="text-xs text-muted-foreground">{t("Only services with the selected type can be added.")}</div></div><Button type="button" variant="outline" size="sm" onClick={addMember}><Plus className="mr-1.5 h-3.5 w-3.5" />{t("Add Member")}</Button></div>
          <div className="grid gap-3 p-4">{routeForm.members.map((member, index) => <div key={index} className="grid grid-cols-[minmax(0,1fr)_120px_120px_36px] items-end gap-3"><div className="grid gap-1.5"><Label className="text-xs">{t("Service")}</Label><Select value={member.service_id} onValueChange={value => setMember(index, { service_id: String(value) })} items={servicesForRoute.map(service => ({ value: String(service.id), label: service.name }))}><SelectTrigger className="w-full"><SelectValue placeholder={t("Select service")} /></SelectTrigger><SelectContent>{servicesForRoute.map(service => <SelectItem key={service.id} value={String(service.id)}>{service.name}</SelectItem>)}</SelectContent></Select></div><div className="grid gap-1.5"><Label className="text-xs">{t("Priority")}</Label><Input type="number" value={member.priority} onChange={event => setMember(index, { priority: event.target.value })} /></div><div className="grid gap-1.5"><Label className="text-xs">{t("Weight")}</Label><Input type="number" min="1" value={member.weight} onChange={event => setMember(index, { weight: event.target.value })} /></div><Button type="button" variant="ghost" size="icon" onClick={() => removeMember(index)} disabled={routeForm.members.length === 1}><X className="h-4 w-4" /></Button></div>)}</div>
        </div>
        <div className="flex items-center justify-between rounded-lg border p-3"><div><div className="text-sm font-medium">{t("Enabled")}</div><div className="text-xs text-muted-foreground">{t("Disabled routes cannot receive calls.")}</div></div><Switch checked={routeForm.enabled} onCheckedChange={checked => setRouteForm(form => ({ ...form, enabled: checked }))} /></div>
      </div><DialogFooter><Button variant="outline" onClick={() => setRouteOpen(false)}>{t("Cancel")}</Button><Button onClick={() => void saveRoute()} disabled={saving}>{t(saving ? "Saving…" : "Save")}</Button></DialogFooter>
    </DialogContent></Dialog>

    <Dialog open={Boolean(deleteServiceTarget)} onOpenChange={open => !open && setDeleteServiceTarget(null)}><DialogContent className="sm:max-w-md"><DialogHeader><DialogTitle>{t("Delete Service")}</DialogTitle><DialogDescription>{t("Delete service {name}? It will also be removed from service routes.", { name: deleteServiceTarget?.name ?? "" })}</DialogDescription></DialogHeader><DialogFooter><Button variant="outline" onClick={() => setDeleteServiceTarget(null)}>{t("Cancel")}</Button><Button variant="destructive" onClick={() => void confirmDeleteService()} disabled={saving}>{t("Delete")}</Button></DialogFooter></DialogContent></Dialog>
    <Dialog open={Boolean(deleteRouteTarget)} onOpenChange={open => !open && setDeleteRouteTarget(null)}><DialogContent className="sm:max-w-md"><DialogHeader><DialogTitle>{t("Delete Service Route")}</DialogTitle><DialogDescription>{t("Delete service route {name}?", { name: deleteRouteTarget?.name ?? "" })}</DialogDescription></DialogHeader><DialogFooter><Button variant="outline" onClick={() => setDeleteRouteTarget(null)}>{t("Cancel")}</Button><Button variant="destructive" onClick={() => void confirmDeleteRoute()} disabled={saving}>{t("Delete")}</Button></DialogFooter></DialogContent></Dialog>
  </div>
}
