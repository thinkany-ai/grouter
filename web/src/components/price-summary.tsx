import { Fragment } from "react"
import { GitBranch } from "lucide-react"
import { HoverTip } from "@/components/hover-tip"
import { useI18n } from "@/lib/i18n"
import { priceRanges, type PriceRuleRow } from "@/lib/price-ranges"
import { SELLING_CHARGE_UNIT_OPTIONS, SELLING_CONDITION_OPERATOR_OPTIONS, type ChargeUnit, type ConditionLogic } from "@/lib/selling-rules"

// VariantRulesDetail lists every rule in match order: its conditions, its
// upstream endpoint (cost rules only), and each charge with its price.
// Per-output prices read better in the unit the model actually generates
const OUTPUT_SUFFIX: Record<string, string> = { image: "/ image", video: "/ video", audio: "/ audio clip", music: "/ track" }
const unitSuffix = (unit: ChargeUnit, modelType?: string) =>
  (unit === "output" && modelType && OUTPUT_SUFFIX[modelType]) || (SELLING_CHARGE_UNIT_OPTIONS.find(o => o.value === unit)?.suffix ?? "")

function VariantRulesDetail({ rules, modelType }: { rules: PriceRuleRow[]; modelType?: string }) {
  const { t } = useI18n()
  const describe = (conditions: PriceRuleRow["conditions"], logic: ConditionLogic) => conditions
    .map(c => `${c.key} ${t(SELLING_CONDITION_OPERATOR_OPTIONS.find(o => o.value === c.operator)?.label ?? c.operator)}${c.value.trim() ? ` ${c.value}` : ""}`)
    .join(logic === "any" ? ` ${t("or")} ` : ` ${t("and")} `)
  return <div className="grid max-h-[60vh] gap-2.5 overflow-y-auto text-[13px]">
    {rules.map((rule, i) => <div key={i} className={i > 0 ? "border-t pt-2.5" : undefined}>
      <div className="flex items-baseline justify-between gap-3">
        <span className="font-medium">{rule.name.trim() || (rule.conditions.length === 0 ? t("Default") : t("Variant {n}", { n: i + 1 }))}</span>
        {rule.upstream_model?.trim() && <span className="min-w-0 truncate font-mono text-[11px] text-muted-foreground">{rule.upstream_model}</span>}
      </div>
      {/* A rule's name already says when it applies; spell out the raw
          conditions only for unnamed rules, which have nothing else */}
      {!rule.name.trim() && rule.conditions.length > 0 && <div className="mt-0.5 break-words font-mono text-[11px] text-muted-foreground">{t("When")} {describe(rule.conditions, rule.condition_logic)}</div>}
      <div className="mt-1 grid gap-0.5 tabular-nums">
        {rule.charges.filter(c => c.price.trim()).map((c, j) => <div key={j} className="flex items-baseline justify-between gap-3">
          <span className="text-muted-foreground">{t(SELLING_CHARGE_UNIT_OPTIONS.find(o => o.value === c.unit)?.label ?? c.unit)}{c.conditions.length > 0 && <span className="ml-1 font-mono text-[11px]">({describe(c.conditions, c.condition_logic)})</span>}</span>
          <span className="shrink-0">${Number(c.price)} <span className="text-xs text-muted-foreground">{t(unitSuffix(c.unit, modelType))}</span></span>
        </div>)}
        {!rule.charges.some(c => c.price.trim()) && <span className="text-xs text-muted-foreground">{t("Not set")}</span>}
      </div>
    </div>)}
  </div>
}

const CHARGE_GROUP_LABELS: Record<ChargeUnit, string> = {
  request: "Request", output: "Output", second: "Output", input_tokens: "Input", output_tokens: "Output",
  cached_input_tokens: "Input", input_characters: "Input", provider_credits: "Credits", parameter_items: "Items",
}

// PriceSummary shows prices per billing unit: token prices as input (with
// cache reads beneath) and output, other units under the side of the request
// they price. Each unit spans every rule and charge, shown as a "min–max"
// range when rules price it differently; the rules themselves show on hover.
export function PriceSummary({ rules, modelType, emptyLabel = "Not set" }: { rules: PriceRuleRow[]; modelType?: string; emptyLabel?: string }) {
  const { t } = useI18n()
  const ranges = priceRanges(rules)
  const usd = (range: { min: number; max: number }) => range.min === range.max ? `$${range.min}` : `$${range.min}–$${range.max}`
  const input = ranges.get("input_tokens"), output = ranges.get("output_tokens"), cached = ranges.get("cached_input_tokens")
  const tokenUnits: ChargeUnit[] = ["input_tokens", "output_tokens", "cached_input_tokens"]
  const others = SELLING_CHARGE_UNIT_OPTIONS.map(o => o.value).filter(unit => !tokenUnits.includes(unit) && ranges.has(unit)).map(unit => ({ unit, range: ranges.get(unit)! }))
  // Non-token charges are grouped under the side of the request they price;
  // units sharing a label (e.g. per clip and per second) stack under it.
  const groups: { label: string; charges: typeof others }[] = []
  for (const c of others) {
    const label = CHARGE_GROUP_LABELS[c.unit]
    const group = groups.find(g => g.label === label)
    if (group) group.charges.push(c)
    else groups.push({ label, charges: [c] })
  }
  const hasTokens = input !== undefined || output !== undefined || cached !== undefined
  return <div className="grid gap-0.5 tabular-nums">
    {(hasTokens || groups.length > 0) && <div className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-0.5">
      {hasTokens && <>
        <span className="text-xs leading-5 text-muted-foreground">{t("Input")}</span>
        <div>
          <div>{input !== undefined ? usd(input) : "–"} <span className="text-xs text-muted-foreground">/ 1M tokens</span></div>
          {cached !== undefined && <div className="text-xs">{usd(cached)} <span className="text-muted-foreground">({t("cached")})</span>/1M</div>}
        </div>
        <span className="text-xs leading-5 text-muted-foreground">{t("Output")}</span>
        <div>{output !== undefined ? usd(output) : "–"} <span className="text-xs text-muted-foreground">/ 1M tokens</span></div>
      </>}
      {groups.map(group => <Fragment key={group.label}>
        <span className="text-xs leading-5 text-muted-foreground">{t(group.label)}</span>
        <div>{group.charges.map((c, i) => <div key={i}>
          {usd(c.range)} <span className="text-xs text-muted-foreground">{t(unitSuffix(c.unit, modelType))}</span>
        </div>)}</div>
      </Fragment>)}
    </div>}
    {ranges.size === 0 && <div className="text-xs text-muted-foreground">{t(emptyLabel)}</div>}
    {rules.length > 1 && <HoverTip width={360} estimatedHeight={80 + rules.length * 90}
      trigger={<span className="inline-flex cursor-help items-center gap-1 text-xs text-primary"><GitBranch className="h-3 w-3"/>{t("{count} variant rules", { count: rules.length })}</span>}>
      <VariantRulesDetail rules={rules} modelType={modelType} />
    </HoverTip>}
  </div>
}
