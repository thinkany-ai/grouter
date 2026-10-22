import { useI18n } from "@/lib/i18n"

// FilterTabs is the segmented list filter used above tables (same look as
// the model type tabs). Labels are translation keys.
export function FilterTabs<T extends string>({ value, options, onChange, label }: {
  value: T
  options: { value: T; label: string }[]
  onChange: (value: T) => void
  label: string
}) {
  const { t } = useI18n()
  return <div className="flex w-fit flex-wrap items-center rounded-lg border bg-muted/35 p-1" role="tablist" aria-label={t(label)}>
    {options.map((option) => <button
      key={option.value}
      type="button"
      role="tab"
      aria-selected={value === option.value}
      onClick={() => onChange(option.value)}
      className={`rounded-md px-4 py-1.5 text-sm font-medium transition-colors ${value === option.value ? "bg-background text-foreground shadow-sm" : "text-muted-foreground hover:text-foreground"}`}
    >{t(option.label)}</button>)}
  </div>
}
