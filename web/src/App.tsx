import { BrowserRouter, Navigate, Outlet, Route, Routes, useSearchParams } from "react-router"
import { AuthProvider, useAuth } from "@/lib/auth"
import { ToastProvider, Toaster } from "@/components/ui/toast"
import { Layout } from "@/components/layout"
import LoginPage from "@/pages/login"
import ApiKeysPage from "@/pages/tokens"
import LogsPage from "@/pages/logs"
import ProvidersPage from "@/pages/channels"
import ModelsPage from "@/pages/models"
import RoutesPage from "@/pages/routes"
import PlaygroundPage from "@/pages/playground"
import RedemptionCodesPage from "@/pages/billing"
import WalletPage from "@/pages/wallet"
import AvailableModelsPage from "@/pages/available-models"
import UsersPage from "@/pages/users"
import UserGroupsPage from "@/pages/user-groups"
import OverviewPage from "@/pages/overview"
import DocsPage from "@/pages/docs"

function AdminRoute() {
  const { user } = useAuth()
  return user?.is_admin ? <Outlet /> : <Navigate to="/playground" replace />
}

function HomeRedirect() {
  const { user, loading } = useAuth()
  if (loading) return null
  if (!user) return <Navigate to="/login" replace />
  return <Navigate to={user.is_admin ? "/providers" : "/overview"} replace />
}

// Preserve bookmarks from the former combined model management page.
function ModelsEntry() {
  const [params] = useSearchParams()
  const legacy = params.get("tab")
  if (legacy === "providers" || legacy === "routes") {
    const next = new URLSearchParams(params)
    next.delete("tab")
    return <Navigate to={{ pathname: `/${legacy}`, search: next.toString() }} replace />
  }
  return <ModelsPage />
}

function App() {
  return <BrowserRouter><AuthProvider><ToastProvider><Routes>
    <Route path="/login" element={<LoginPage />} />
    <Route element={<Layout />}>
      <Route path="/overview" element={<OverviewPage />} />
      <Route path="/available-models" element={<AvailableModelsPage />} />
      <Route path="/playground" element={<PlaygroundPage />} />
      <Route path="/docs" element={<DocsPage />} />
      <Route path="/keys" element={<ApiKeysPage />} />
      <Route path="/apikeys" element={<Navigate to="/keys" replace />} />
      <Route path="/logs" element={<LogsPage />} />
      <Route path="/wallet" element={<WalletPage />} />
      <Route path="/billing" element={<Navigate to="/wallet" replace />} />
      <Route path="/redeem" element={<Navigate to="/wallet" replace />} />
      <Route element={<AdminRoute />}>
        <Route path="/providers" element={<ProvidersPage />} />
        <Route path="/models" element={<ModelsEntry />} />
        <Route path="/routes" element={<RoutesPage />} />
        <Route path="/redemption-codes" element={<RedemptionCodesPage />} />
        <Route path="/users" element={<UsersPage />} />
        <Route path="/user-groups" element={<UserGroupsPage />} />
      </Route>
    </Route>
    <Route path="*" element={<HomeRedirect />} />
  </Routes><Toaster /></ToastProvider></AuthProvider></BrowserRouter>
}

export default App
