import { useSearchParams } from "react-router"
import ProvidersPage from "@/pages/channels"
import ModelsPage from "@/pages/models"
import RoutesPage from "@/pages/routes"
import type { ModelManagementTab } from "@/components/model-management-header"

export default function ModelManagementPage() {
  const [searchParams, setSearchParams] = useSearchParams()
  const requestedTab = searchParams.get("tab")
  const activeTab: ModelManagementTab = requestedTab === "providers" || requestedTab === "routes" ? requestedTab : "models"

  const setActiveTab = (tab: ModelManagementTab) => {
    const nextParams = new URLSearchParams(searchParams)
    if (tab === "models") nextParams.delete("tab")
    else nextParams.set("tab", tab)
    setSearchParams(nextParams, { replace: true })
  }

  if (activeTab === "providers") return <ProvidersPage activeTab={activeTab} onTabChange={setActiveTab} />
  if (activeTab === "routes") return <RoutesPage activeTab={activeTab} onTabChange={setActiveTab} />
  return <ModelsPage activeTab={activeTab} onTabChange={setActiveTab} />
}
