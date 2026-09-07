import { Cpu, Plus, Radio, Route as RouteIcon } from "lucide-react"
import { Button } from "@/components/ui/button"
import { RefreshButton } from "@/components/data-list-controls"
import { useI18n } from "@/lib/i18n"

export type ModelManagementTab = "providers" | "models" | "routes"

interface ModelManagementHeaderProps {
  activeTab: ModelManagementTab
  loading: boolean
  createDisabled?: boolean
  onTabChange: (tab: ModelManagementTab) => void
  onRefresh: () => void | Promise<void>
  onCreate: () => void
}

export function ModelManagementHeader({
  activeTab,
  loading,
  createDisabled = false,
  onTabChange,
  onRefresh,
  onCreate,
}: ModelManagementHeaderProps) {
  const { t } = useI18n()
  const createLabel = activeTab === "providers" ? "Add Provider" : activeTab === "models" ? "Add Model" : "Add Route"

  return <>
    <div className="flex items-end justify-between gap-4">
      <div>
        <h1 className="text-2xl font-bold tracking-tight">{t("Models")}</h1>
        <p className="text-muted-foreground">{t("Configure model providers, upstream models, and routes for load balancing, failover, and caller pricing.")}</p>
      </div>
      <div className="flex items-center gap-2">
        <RefreshButton loading={loading} onRefresh={onRefresh} />
        <Button onClick={onCreate} disabled={createDisabled}>
          <Plus className="mr-2 h-4 w-4" />
          {t(createLabel)}
        </Button>
      </div>
    </div>

    <div className="inline-flex rounded-lg border bg-muted/50 p-1" role="tablist" aria-label={t("Models")}>
      <button
        type="button"
        role="tab"
        aria-selected={activeTab === "providers"}
        onClick={() => onTabChange("providers")}
        className={`flex items-center gap-2 rounded-md px-4 py-2 text-sm font-medium transition-colors ${activeTab === "providers" ? "bg-background text-foreground shadow-sm" : "text-muted-foreground hover:text-foreground"}`}
      >
        <Radio className="h-4 w-4" />
        {t("Providers")}
      </button>
      <button
        type="button"
        role="tab"
        aria-selected={activeTab === "models"}
        onClick={() => onTabChange("models")}
        className={`flex items-center gap-2 rounded-md px-4 py-2 text-sm font-medium transition-colors ${activeTab === "models" ? "bg-background text-foreground shadow-sm" : "text-muted-foreground hover:text-foreground"}`}
      >
        <Cpu className="h-4 w-4" />
        {t("Models")}
      </button>
      <button
        type="button"
        role="tab"
        aria-selected={activeTab === "routes"}
        onClick={() => onTabChange("routes")}
        className={`flex items-center gap-2 rounded-md px-4 py-2 text-sm font-medium transition-colors ${activeTab === "routes" ? "bg-background text-foreground shadow-sm" : "text-muted-foreground hover:text-foreground"}`}
      >
        <RouteIcon className="h-4 w-4" />
        {t("Model Routes")}
      </button>
    </div>
  </>
}
