import { ChevronLeft, ChevronRight, RefreshCw } from "lucide-react"

import { Button } from "@/components/ui/button"
import { PAGE_SIZE } from "@/lib/pagination"
import { useI18n } from "@/lib/i18n"

interface RefreshButtonProps {
  loading: boolean
  onRefresh: () => void | Promise<void>
}

function RefreshButton({ loading, onRefresh }: RefreshButtonProps) {
  const { t } = useI18n()
  return (
    <Button
      type="button"
      variant="outline"
      onClick={() => void onRefresh()}
      disabled={loading}
      aria-label={t("Refresh")}
    >
      <RefreshCw className={loading ? "animate-spin" : ""} />
      {t("Refresh")}
    </Button>
  )
}

interface DataPaginationProps {
  page: number
  total: number
  loading?: boolean
  onPageChange: (page: number) => void
}

function DataPagination({ page, total, loading = false, onPageChange }: DataPaginationProps) {
  const { t } = useI18n()
  const totalPages = Math.max(1, Math.ceil(total / PAGE_SIZE))
  const currentPage = Math.min(page, totalPages)
  const start = total === 0 ? 0 : (currentPage - 1) * PAGE_SIZE + 1
  const end = Math.min(currentPage * PAGE_SIZE, total)

  return (
    <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <p className="text-sm text-muted-foreground">
        {total === 0 ? t("No results") : t("Showing {start}-{end} of {total}", { start, end, total })}
      </p>
      <div className="flex items-center gap-2">
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={currentPage <= 1 || loading}
          onClick={() => onPageChange(currentPage - 1)}
        >
          <ChevronLeft />
          {t("Previous")}
        </Button>
        <span className="min-w-16 text-center text-xs tabular-nums text-muted-foreground">
          {currentPage} / {totalPages}
        </span>
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={currentPage >= totalPages || loading}
          onClick={() => onPageChange(currentPage + 1)}
        >
          {t("Next")}
          <ChevronRight />
        </Button>
      </div>
    </div>
  )
}

export { DataPagination, RefreshButton }
