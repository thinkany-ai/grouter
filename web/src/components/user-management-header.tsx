import { Plus } from "lucide-react"

import { RefreshButton } from "@/components/data-list-controls"
import { Button } from "@/components/ui/button"
import { useI18n } from "@/lib/i18n"

export type UserManagementPage = "users" | "groups"

interface UserManagementHeaderProps {
  page: UserManagementPage
  loading: boolean
  onRefresh: () => void | Promise<void>
  onCreate: () => void
}

export function UserManagementHeader({ page, loading, onRefresh, onCreate }: UserManagementHeaderProps) {
  const { t } = useI18n()
  const title = page === "users" ? "Users" : "User Groups"
  const description = page === "users" ? "Manage sign-in accounts, group access, and wallet assignments." : "A group limits available models and applies its price multiplier."

  return <div className="flex items-end justify-between gap-4">
    <div>
      <h1 className="text-2xl font-bold tracking-tight">{t(title)}</h1>
      <p className="text-muted-foreground">{t(description)}</p>
    </div>
    <div className="flex items-center gap-2">
      <RefreshButton loading={loading} onRefresh={onRefresh} />
      <Button onClick={onCreate}>
        <Plus className="mr-2 h-4 w-4" />
        {t(page === "users" ? "Add user" : "Add user group")}
      </Button>
    </div>
  </div>
}
