import { useState, type ReactNode } from "react"
import { cn } from "@/lib/utils"

// HoverTip shows a floating panel while the trigger is hovered. Table
// wrappers clip overflow, so the panel is fixed-positioned from the
// trigger's rect and flips above it near the bottom of the viewport.
export function HoverTip({ trigger, children, width = 320, estimatedHeight = 160, className }: {
  trigger: ReactNode
  children: ReactNode
  width?: number
  estimatedHeight?: number
  className?: string
}) {
  const [pos, setPos] = useState<{ left: number; top: number; above: boolean } | null>(null)
  return (
    <span
      className="inline-flex"
      onMouseEnter={(e) => {
        const rect = e.currentTarget.getBoundingClientRect()
        const above = rect.bottom + estimatedHeight > window.innerHeight
        setPos({ left: Math.max(8, Math.min(rect.left - 12, window.innerWidth - width - 8)), top: above ? rect.top - 8 : rect.bottom + 8, above })
      }}
      onMouseLeave={() => setPos(null)}
    >
      {trigger}
      {pos && (
        <div
          style={{ position: "fixed", left: pos.left, top: pos.top, width, transform: pos.above ? "translateY(-100%)" : undefined }}
          className={cn("z-50 whitespace-normal rounded-lg border bg-popover p-3 font-normal text-popover-foreground shadow-lg", className)}
        >
          {children}
        </div>
      )}
    </span>
  )
}
