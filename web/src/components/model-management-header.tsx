import type { ReactNode } from "react"
import { Plus } from "lucide-react"
import { Button } from "@/components/ui/button"
import { RefreshButton } from "@/components/data-list-controls"
import { useI18n } from "@/lib/i18n"

export type ModelManagementPage = "providers" | "models" | "routes"

interface ModelManagementHeaderProps {
  page: ModelManagementPage
  loading: boolean
  createDisabled?: boolean
  onRefresh: () => void | Promise<void>
  onCreate: () => void
  actions?: ReactNode // extra page-specific buttons shown before Refresh
}

export function ModelManagementHeader({
  page,
  loading,
  createDisabled = false,
  onRefresh,
  onCreate,
  actions,
}: ModelManagementHeaderProps) {
  const { t } = useI18n()
  const createLabel = page === "providers" ? "Add Provider" : page === "models" ? "Add Model" : "Add Route"

  const title = page === "providers" ? "Providers" : page === "models" ? "Models" : "Model Routes"
  const description = page === "providers" ? "Configure upstream model providers and their API credentials." : page === "models" ? "Configure upstream models and their cost prices." : "Route models with load balancing, failover, and caller pricing."

  return <>
    <div className="flex items-end justify-between gap-4">
      <div>
        <h1 className="text-2xl font-bold tracking-tight">{t(title)}</h1>
        <p className="text-muted-foreground">{t(description)}</p>
      </div>
      <div className="flex items-center gap-2">
        {actions}
        <RefreshButton loading={loading} onRefresh={onRefresh} />
        <Button onClick={onCreate} disabled={createDisabled}>
          <Plus className="mr-2 h-4 w-4" />
          {t(createLabel)}
        </Button>
      </div>
    </div>

  </>
}
