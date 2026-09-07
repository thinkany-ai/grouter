import { useState, useEffect, type FormEvent } from "react"
import { useNavigate } from "react-router"
import { ShieldCheck, Network, Activity, ArrowRight } from "lucide-react"
import { useAuth } from "@/lib/auth"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"

export default function LoginPage() {
  const { isAuthenticated, login } = useAuth()
  const navigate = useNavigate()
  const [username, setUsername] = useState("")
  const [password, setPassword] = useState("")
  const [error, setError] = useState("")
  const [loading, setLoading] = useState(false)

  useEffect(() => { if (isAuthenticated) navigate("/overview", { replace: true }) }, [isAuthenticated, navigate])

  async function handleSubmit(e: FormEvent) {
    e.preventDefault(); setError("")
    if (!username.trim() || !password) { setError("Enter your username and password."); return }
    setLoading(true)
    try {
      const user = await login(username, password)
      navigate(user.is_admin ? "/models?tab=providers" : "/overview", { replace: true })
    } catch (err) { setError(err instanceof Error ? err.message : "Authentication failed. Please try again.") }
    finally { setLoading(false) }
  }

  return <div className="relative grid min-h-screen grid-cols-1 overflow-hidden bg-[#171512] text-stone-100 lg:grid-cols-[1.1fr_.9fr]">
    <div className="relative hidden flex-col justify-between overflow-hidden border-r border-white/10 p-12 lg:flex">
      <div className="absolute inset-0 opacity-50" style={{ backgroundImage: "radial-gradient(circle at 12% 18%, rgba(1,72,253,.34), transparent 24rem), linear-gradient(rgba(255,255,255,.035) 1px, transparent 1px), linear-gradient(90deg, rgba(255,255,255,.035) 1px, transparent 1px)", backgroundSize: "auto, 54px 54px, 54px 54px" }} />
      <div className="relative flex items-center gap-3"><img src="/logo.png" alt="gRouter" className="size-8" /><div><div className="text-lg font-bold tracking-[-.03em]">gRouter</div><div className="font-mono text-[10px] uppercase tracking-[.16em] text-stone-500">Intelligent API Gateway</div></div></div>
      <div className="relative max-w-xl pb-8"><div className="mb-6 inline-flex items-center gap-2 rounded-full border border-white/10 bg-white/5 px-3 py-1.5 text-xs text-stone-400"><span className="size-1.5 rounded-full bg-blue-400 shadow-[0_0_10px_rgba(96,165,250,.8)]"/>One endpoint. Every model.</div><h1 className="text-[54px] font-semibold leading-[1.02] tracking-[-.055em]">Route intelligence,<br/><span className="text-blue-400">without the noise.</span></h1><p className="mt-6 max-w-lg text-[15px] leading-7 text-stone-400">A focused control plane for model routing, provider failover, pricing and API access.</p>
        <div className="mt-10 grid grid-cols-3 gap-3">{[[Network,"Smart routing"],[Activity,"Live telemetry"],[ShieldCheck,"Key isolation"]].map(([Icon,label]) => { const I = Icon as typeof Network; return <div key={label as string} className="rounded-xl border border-white/8 bg-white/[.035] p-4"><I className="mb-5 size-4 text-blue-400"/><div className="text-xs font-medium text-stone-300">{label as string}</div></div> })}</div>
      </div>
      <div className="relative font-mono text-[10px] uppercase tracking-[.14em] text-stone-600">grouter control plane · secure session</div>
    </div>
    <div className="flex items-center justify-center bg-background p-12 text-foreground">
      <form onSubmit={handleSubmit} className="w-full max-w-[390px]">
        <div className="mb-9"><h2 className="text-[32px] font-semibold tracking-[-.045em]">Welcome back</h2><p className="mt-2 text-sm leading-6 text-muted-foreground">Sign in to your gRouter workspace.</p></div>
        <div className="space-y-5"><div className="space-y-2"><Label htmlFor="username">Username</Label><Input id="username" autoComplete="username" placeholder="your_username" value={username} onChange={e => setUsername(e.target.value)} autoFocus className="h-12"/></div><div className="space-y-2"><Label htmlFor="password">Password</Label><Input id="password" type="password" autoComplete="current-password" placeholder="••••••••" value={password} onChange={e => setPassword(e.target.value)} className="h-12"/></div></div>
        {error && <div className="mt-3 rounded-lg border border-destructive/15 bg-destructive/5 px-3 py-2 text-xs text-destructive">{error}</div>}
        <Button type="submit" size="lg" className="mt-6 w-full" disabled={loading}>{loading ? "Authenticating…" : <>Open console <ArrowRight className="ml-auto"/></>}</Button>
        <p className="mt-5 text-center text-[11px] text-muted-foreground">Your session is securely separated from other workspace users.</p>
      </form>
    </div>
  </div>
}
