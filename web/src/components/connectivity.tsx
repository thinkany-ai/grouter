import { useEffect, useRef, useState } from "react"
import { CircleHelp, Loader2 } from "lucide-react"
import { useI18n } from "@/lib/i18n"
import { formatLatency, type TestOutcome } from "@/lib/connectivity"

export function SelectionCheckbox({ checked, indeterminate = false, onChange, label }: { checked: boolean; indeterminate?: boolean; onChange: (checked: boolean) => void; label: string }) {
  const ref = useRef<HTMLInputElement>(null)
  useEffect(() => {
    if (ref.current) ref.current.indeterminate = indeterminate
  }, [indeterminate])
  return (
    <input
      ref={ref}
      type="checkbox"
      checked={checked}
      onChange={(e) => onChange(e.target.checked)}
      aria-label={label}
      className="h-4 w-4 cursor-pointer rounded border-input align-middle accent-primary"
    />
  )
}

// ConnectivityStatus shows the outcome of the last one-click test: latency
// on success, "Failed" with the error behind a hover tip otherwise.
export function ConnectivityStatus({ result, testing }: { result: TestOutcome; testing: boolean }) {
  const { t } = useI18n()
  if (testing) {
    return <span className="inline-flex items-center gap-1.5 text-xs text-muted-foreground"><Loader2 className="h-3.5 w-3.5 animate-spin" />{t("Testing…")}</span>
  }
  if (!result.last_test_at) {
    return <span className="text-xs text-muted-foreground">{t("Not tested")}</span>
  }
  const testedAt = new Date(result.last_test_at).toLocaleString()
  if (result.last_test_ok) {
    return (
      <span className="inline-flex items-center gap-1.5 text-xs font-medium text-emerald-700 dark:text-emerald-400" title={`${t("Last tested")}: ${testedAt}`}>
        <span className="h-2 w-2 rounded-full bg-emerald-500" />
        {formatLatency(result.last_test_latency_ms)}
      </span>
    )
  }
  return (
    <span className="inline-flex items-center gap-1.5 text-xs font-medium text-destructive">
      <span className="h-2 w-2 shrink-0 rounded-full bg-destructive" />
      {t("Failed")}
      <ErrorTip title={`${t("Last tested")}: ${testedAt}`} message={result.last_test_error || t("Unknown error")} />
    </span>
  )
}

// ErrorTip reveals a test error on hover. Table wrappers clip overflow, so
// the panel is fixed-positioned from the trigger's rect.
function ErrorTip({ title, message }: { title: string; message: string }) {
  const [pos, setPos] = useState<{ left: number; top: number; above: boolean } | null>(null)
  return (
    <span
      className="inline-flex"
      onMouseEnter={(e) => {
        const rect = e.currentTarget.getBoundingClientRect()
        const above = rect.bottom + 160 > window.innerHeight
        setPos({ left: Math.max(8, Math.min(rect.left - 12, window.innerWidth - 328)), top: above ? rect.top - 8 : rect.bottom + 8, above })
      }}
      onMouseLeave={() => setPos(null)}
    >
      <CircleHelp className="size-3.5 cursor-help text-destructive/70 hover:text-destructive" />
      {pos && (
        <div
          style={{ position: "fixed", left: pos.left, top: pos.top, transform: pos.above ? "translateY(-100%)" : undefined }}
          className="z-50 w-80 whitespace-normal rounded-lg border bg-popover p-3 font-normal text-popover-foreground shadow-lg"
        >
          <div className="text-[11px] text-muted-foreground">{title}</div>
          <div className="mt-1.5 break-words text-[13px]">{message}</div>
        </div>
      )}
    </span>
  )
}
