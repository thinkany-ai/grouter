import { useEffect, useRef, useState } from "react"
import { Check, ChevronsUpDown, Search } from "lucide-react"
import { cn } from "@/lib/utils"

// selectedLabel, when set, replaces label on the closed trigger, e.g. to show
// a unique id where several options share a display label.
// meta is a short right-aligned note on the option, such as a price.
export type SearchableSelectOption = { value: string; label: string; description?: string; selectedLabel?: string; meta?: string }

interface SearchableSelectProps {
  options: SearchableSelectOption[]
  value: string
  onValueChange: (value: string) => void
  placeholder?: string
  searchPlaceholder?: string
  emptyLabel?: string
  className?: string
}

// SearchableSelect is a single-choice dropdown with a filter box on top. It
// matches labels and descriptions case-insensitively and keeps the caller's
// option order, so callers sort the options themselves.
export function SearchableSelect({
  options,
  value,
  onValueChange,
  placeholder = "",
  searchPlaceholder = "",
  emptyLabel = "",
  className,
}: SearchableSelectProps) {
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState("")
  const rootRef = useRef<HTMLDivElement>(null)
  const selected = options.find((option) => option.value === value)
  const normalizedQuery = query.trim().toLocaleLowerCase()
  const filtered = normalizedQuery
    ? options.filter((option) => `${option.label} ${option.description ?? ""}`.toLocaleLowerCase().includes(normalizedQuery))
    : options

  const close = () => {
    setOpen(false)
    setQuery("")
  }

  useEffect(() => {
    if (!open) return
    const handlePointerDown = (event: PointerEvent) => {
      if (!rootRef.current?.contains(event.target as Node)) close()
    }
    document.addEventListener("pointerdown", handlePointerDown)
    return () => document.removeEventListener("pointerdown", handlePointerDown)
  }, [open])

  const focusOption = (from: Element | null, step: 1 | -1) => {
    const items = Array.from(rootRef.current?.querySelectorAll<HTMLButtonElement>("[data-select-option]") ?? [])
    const index = from ? items.indexOf(from as HTMLButtonElement) : -1
    const next = items[index + step]
    if (next) next.focus()
    else if (step === -1) rootRef.current?.querySelector<HTMLInputElement>("input")?.focus()
  }

  return (
    <div
      ref={rootRef}
      className={cn("relative w-full", className)}
      onKeyDown={(event) => {
        if (open && event.key === "Escape") {
          event.preventDefault()
          event.stopPropagation()
          close()
        }
      }}
    >
      <button
        type="button"
        aria-haspopup="listbox"
        aria-expanded={open}
        onClick={() => {
          setOpen((current) => !current)
          setQuery("")
        }}
        className="flex h-9 w-full items-center justify-between gap-2 rounded-lg border border-input bg-transparent px-3 text-left text-sm outline-none transition-colors hover:bg-accent/50 focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 aria-expanded:border-ring aria-expanded:ring-3 aria-expanded:ring-ring/50 dark:bg-input/30"
      >
        <span className={cn("min-w-0 flex-1 truncate", !selected && "text-muted-foreground")}>{selected ? (selected.selectedLabel ?? selected.label) : placeholder}</span>
        <ChevronsUpDown className="size-4 shrink-0 text-muted-foreground" />
      </button>

      {open && (
        <div className="absolute top-full left-0 z-[70] mt-1 w-full isolate overflow-hidden rounded-lg border border-border bg-popover text-popover-foreground shadow-xl">
          <div className="relative border-b border-border bg-popover p-2">
            <Search className="pointer-events-none absolute left-4 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
            <input
              autoFocus
              value={query}
              onChange={(event) => setQuery(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === "ArrowDown") {
                  event.preventDefault()
                  focusOption(null, 1)
                } else if (event.key === "Enter" && filtered.length > 0) {
                  event.preventDefault()
                  onValueChange(filtered[0].value)
                  close()
                }
              }}
              placeholder={searchPlaceholder}
              className="h-9 w-full rounded-md border border-input bg-background pr-3 pl-9 text-sm outline-none placeholder:text-muted-foreground focus:border-ring focus:ring-2 focus:ring-ring/40"
            />
          </div>

          <div role="listbox" className="max-h-72 overflow-y-auto overscroll-contain bg-popover p-1">
            {filtered.length === 0 ? (
              <div className="px-3 py-8 text-center text-sm text-muted-foreground">{emptyLabel}</div>
            ) : filtered.map((option) => {
              const isSelected = option.value === value
              return (
                <button
                  key={option.value}
                  type="button"
                  role="option"
                  aria-selected={isSelected}
                  data-select-option
                  onClick={() => {
                    onValueChange(option.value)
                    close()
                  }}
                  onKeyDown={(event) => {
                    if (event.key === "ArrowDown" || event.key === "ArrowUp") {
                      event.preventDefault()
                      focusOption(event.currentTarget, event.key === "ArrowDown" ? 1 : -1)
                    }
                  }}
                  className="flex min-h-9 w-full min-w-0 items-center gap-2 rounded-md px-2 py-1.5 text-left text-sm outline-none hover:bg-accent focus-visible:bg-accent focus-visible:text-accent-foreground aria-selected:bg-accent"
                >
                  <span className="flex size-4 shrink-0 items-center justify-center text-primary">
                    {isSelected && <Check className="size-4" />}
                  </span>
                  <span className="min-w-0 flex-1">
                    <span className="block truncate">{option.label}</span>
                    {option.description && <span className="block truncate font-mono text-xs text-muted-foreground">{option.description}</span>}
                  </span>
                  {option.meta && <span className="shrink-0 whitespace-nowrap text-right text-xs tabular-nums text-muted-foreground">{option.meta}</span>}
                </button>
              )
            })}
          </div>
        </div>
      )}
    </div>
  )
}
