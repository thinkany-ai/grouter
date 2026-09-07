import { BrowserRouter, Navigate, Outlet, Route, Routes } from "react-router"
import { AuthProvider, useAuth } from "@/lib/auth"
import { ToastProvider, Toaster } from "@/components/ui/toast"
import { Layout } from "@/components/layout"
import LoginPage from "@/pages/login"
import ProvidersPage from "@/pages/channels"
import ApiKeysPage from "@/pages/tokens"
import LogsPage from "@/pages/logs"
import ModelManagementPage from "@/pages/model-management"
import PlaygroundPage from "@/pages/playground"
import RedemptionCodesPage from "@/pages/billing"
import WalletPage from "@/pages/wallet"
import UsersPage from "@/pages/users"
import UserGroupsPage from "@/pages/user-groups"
import OverviewPage from "@/pages/overview"
import DocsPage from "@/pages/docs"
import ServicesPage from "@/pages/services"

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

function App() {
  return <BrowserRouter><AuthProvider><ToastProvider><Routes>
    <Route path="/login" element={<LoginPage />} />
    <Route element={<Layout />}>
      <Route path="/overview" element={<OverviewPage />} />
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
        <Route path="/models" element={<ModelManagementPage />} />
        <Route path="/routes" element={<Navigate to="/models?tab=routes" replace />} />
        <Route path="/services" element={<ServicesPage />} />
        <Route path="/runtimes" element={<Navigate to="/services" replace />} />
        <Route path="/redemption-codes" element={<RedemptionCodesPage />} />
        <Route path="/users" element={<UsersPage />} />
        <Route path="/user-groups" element={<UserGroupsPage />} />
      </Route>
    </Route>
    <Route path="*" element={<HomeRedirect />} />
  </Routes><Toaster /></ToastProvider></AuthProvider></BrowserRouter>
}

export default App
