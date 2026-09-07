import { useSearchParams } from "react-router"
import ModelsPage from "@/pages/models"
import RoutesPage from "@/pages/routes"
import type { ModelManagementTab } from "@/components/model-management-header"

export default function ModelManagementPage() {
  const [searchParams, setSearchParams] = useSearchParams()
  const activeTab: ModelManagementTab = searchParams.get("tab") === "routes" ? "routes" : "models"

  const setActiveTab = (tab: ModelManagementTab) => {
    const nextParams = new URLSearchParams(searchParams)
    if (tab === "routes") nextParams.set("tab", "routes")
    else nextParams.delete("tab")
    setSearchParams(nextParams, { replace: true })
  }

  return activeTab === "routes"
    ? <RoutesPage activeTab={activeTab} onTabChange={setActiveTab} />
    : <ModelsPage activeTab={activeTab} onTabChange={setActiveTab} />
}
