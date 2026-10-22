import { ChevronDown, ChevronUp, Plus, ReceiptText, Trash2, X } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { useI18n } from "@/lib/i18n"
import { defaultSellingCharges, newSellingCharge, sellingConditionNeedsValue, SELLING_CHARGE_UNIT_OPTIONS, SELLING_CONDITION_OPERATOR_OPTIONS, SELLING_CONDITION_PATHS, type ChargeUnit, type ConditionLogic, type ConditionOperator, type SellingChargeRow, type SellingConditionRow, type SellingRuleRow } from "@/lib/selling-rules"

type Props = { modelType: string; rules: SellingRuleRow[]; onChange: (rules: SellingRuleRow[]) => void }

export function SellingRuleEditor({ modelType, rules, onChange }: Props) {
  const { t } = useI18n()
  const setRule = (index: number, patch: Partial<SellingRuleRow>) => onChange(rules.map((rule, i) => i === index ? { ...rule, ...patch } : rule))
  const addRule = () => {
    const key = modelType === "video" ? "resolution" : modelType === "image" ? "quality" : modelType === "audio" ? "voice" : modelType === "music" ? "instrumental" : modelType === "search" ? "mode" : modelType === "fetch" ? "format" : "params.variant"
    const rule: SellingRuleRow = { name: "", condition_logic: "all", conditions: [{ key, operator: "equals", value: "" }], charges: defaultSellingCharges(modelType) }
    const fallbackIndex = rules.findIndex(item => item.conditions.length === 0)
    const next = [...rules]
    next.splice(fallbackIndex < 0 ? next.length : fallbackIndex, 0, rule)
    onChange(next)
  }
  const moveRule = (from: number, to: number) => {
    if (to < 0 || to >= rules.length) return
    const next = [...rules]
    const [rule] = next.splice(from, 1)
    next.splice(to, 0, rule)
    onChange(next)
  }
  const setCondition = (ruleIndex: number, conditionIndex: number, patch: Partial<SellingConditionRow>) => setRule(ruleIndex, { conditions: rules[ruleIndex].conditions.map((condition, index) => index === conditionIndex ? { ...condition, ...patch } : condition) })
  const addCondition = (ruleIndex: number) => setRule(ruleIndex, { conditions: [...rules[ruleIndex].conditions, { key: "", operator: "equals", value: "" }] })
  const removeCondition = (ruleIndex: number, conditionIndex: number) => {
    const conditions = rules[ruleIndex].conditions.filter((_, index) => index !== conditionIndex)
    setRule(ruleIndex, { conditions, ...(conditions.length ? {} : { condition_logic: "all" }) })
  }
  const setCharge = (ruleIndex: number, chargeIndex: number, patch: Partial<SellingChargeRow>) => setRule(ruleIndex, { charges: rules[ruleIndex].charges.map((charge, index) => index === chargeIndex ? { ...charge, ...patch } : charge) })
  const addCharge = (ruleIndex: number) => {
    const unit = SELLING_CHARGE_UNIT_OPTIONS.find(option => !rules[ruleIndex].charges.some(charge => charge.unit === option.value))?.value ?? "request"
    setRule(ruleIndex, { charges: [...rules[ruleIndex].charges, newSellingCharge(unit)] })
  }
  const setChargeCondition = (ruleIndex: number, chargeIndex: number, conditionIndex: number, patch: Partial<SellingConditionRow>) => setCharge(ruleIndex, chargeIndex, { conditions: rules[ruleIndex].charges[chargeIndex].conditions.map((condition, index) => index === conditionIndex ? { ...condition, ...patch } : condition) })

  const renderCondition = (condition: SellingConditionRow, onPatch: (patch: Partial<SellingConditionRow>) => void, onRemove: () => void, listID: string) => <div className="grid gap-1">
    <div className="grid grid-cols-[minmax(0,1fr)_112px_28px] items-center gap-1.5">
      <Input list={listID} value={condition.key} onChange={event => onPatch({ key: event.target.value })} placeholder="resolution" className="h-8 font-mono text-[11px]" />
      <datalist id={listID}>{(SELLING_CONDITION_PATHS[modelType] ?? []).map(path => <option key={path} value={path} />)}</datalist>
      <Select value={condition.operator} onValueChange={value => onPatch({ operator: String(value) as ConditionOperator })} items={SELLING_CONDITION_OPERATOR_OPTIONS.map(item => ({ value: item.value, label: t(item.label) }))}>
        <SelectTrigger className="h-8 text-[11px]"><SelectValue /></SelectTrigger>
        <SelectContent>{SELLING_CONDITION_OPERATOR_OPTIONS.map(item => <SelectItem key={item.value} value={item.value}>{t(item.label)}</SelectItem>)}</SelectContent>
      </Select>
      <Button variant="ghost" size="icon" className="h-7 w-7" aria-label="Remove condition" onClick={onRemove}><X className="h-3.5 w-3.5 text-muted-foreground" /></Button>
    </div>
    {sellingConditionNeedsValue(condition.operator) && <Input value={condition.value} onChange={event => onPatch({ value: event.target.value })} placeholder={condition.operator === "in" ? '["1080p", "2K"]' : "2K"} className="h-8 font-mono text-[11px]" />}
  </div>

  return <div className="overflow-hidden rounded-xl border border-emerald-200/80 bg-emerald-50/25 dark:border-emerald-900/60 dark:bg-emerald-950/15">
    <div className="flex items-start justify-between gap-4 border-b border-emerald-200/70 px-4 py-3 dark:border-emerald-900/50">
      <div className="flex min-w-0 gap-2.5">
        <div className="mt-0.5 rounded-md bg-emerald-100 p-1.5 text-emerald-700 dark:bg-emerald-900/60 dark:text-emerald-300"><ReceiptText className="h-4 w-4" /></div>
        <div><Label>{t("Selling price rules")}</Label><p className="mt-0.5 text-xs leading-5 text-muted-foreground">{t("Rules run from top to bottom. The first match determines what the caller is charged.")}</p></div>
      </div>
      <Button variant="outline" size="sm" onClick={addRule} className="shrink-0 bg-background"><Plus className="mr-1.5 h-3.5 w-3.5" />{t("Add rule")}</Button>
    </div>
    <div className="space-y-3 p-3">
      {rules.length === 0 && <div className="rounded-lg border border-dashed border-emerald-200 bg-background/70 px-4 py-4 text-center dark:border-emerald-900"><p className="text-sm font-medium">{t("No selling price rule")}</p><p className="mt-1 text-xs text-muted-foreground">{t("Add a default rule, then choose one or more billing units.")}</p></div>}
      {rules.map((rule, ruleIndex) => <div key={ruleIndex} className="rounded-lg border bg-background shadow-sm">
        <div className="flex items-center gap-2 border-b px-3 py-2.5">
          <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-emerald-100 font-mono text-[11px] font-semibold text-emerald-700 dark:bg-emerald-900/60 dark:text-emerald-300">{ruleIndex + 1}</span>
          <Input value={rule.name} onChange={event => setRule(ruleIndex, { name: event.target.value })} placeholder={t("Rule name, e.g. 2K video")} className="h-8 border-0 bg-transparent px-1 text-sm font-medium shadow-none focus-visible:ring-0" />
          <div className="flex shrink-0 items-center">
            <Button variant="ghost" size="icon" className="h-7 w-7" aria-label="Move selling rule up" disabled={ruleIndex === 0} onClick={() => moveRule(ruleIndex, ruleIndex - 1)}><ChevronUp className="h-3.5 w-3.5" /></Button>
            <Button variant="ghost" size="icon" className="h-7 w-7" aria-label="Move selling rule down" disabled={ruleIndex === rules.length - 1} onClick={() => moveRule(ruleIndex, ruleIndex + 1)}><ChevronDown className="h-3.5 w-3.5" /></Button>
          </div>
          <Button variant="ghost" size="icon" className="h-8 w-8" aria-label="Remove selling rule" onClick={() => onChange(rules.filter((_, index) => index !== ruleIndex))}><Trash2 className="h-3.5 w-3.5 text-muted-foreground" /></Button>
        </div>
        <div className="grid gap-3 p-3 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.15fr)]">
          <div className="rounded-md border border-dashed p-2.5">
            <div className="mb-2 flex items-center justify-between gap-2">
              <div><span className="text-[10px] font-semibold uppercase tracking-wide text-muted-foreground">{t("When request")}</span><p className="text-[10px] text-muted-foreground">{rule.conditions.length ? t("Match public request fields") : t("Matches any request")}</p></div>
              <div className="flex items-center gap-1">
                {rule.conditions.length > 1 && <Select value={rule.condition_logic} onValueChange={value => setRule(ruleIndex, { condition_logic: String(value) as ConditionLogic })} items={[{ value: "all", label: t("All (AND)") }, { value: "any", label: t("Any (OR)") }]}><SelectTrigger className="h-7 w-[94px] text-[10px]"><SelectValue /></SelectTrigger><SelectContent><SelectItem value="all">{t("All (AND)")}</SelectItem><SelectItem value="any">{t("Any (OR)")}</SelectItem></SelectContent></Select>}
                <Button variant="ghost" size="sm" className="h-7 px-2 text-[10px]" onClick={() => addCondition(ruleIndex)}><Plus className="mr-1 h-3 w-3" />{t("Condition")}</Button>
              </div>
            </div>
            <div className="space-y-2">{rule.conditions.map((condition, conditionIndex) => <div key={conditionIndex}>
              {conditionIndex > 0 && <div className="mb-1.5 text-center font-mono text-[9px] font-bold text-emerald-600">{t(rule.condition_logic === "any" ? "OR" : "AND")}</div>}
              {renderCondition(condition, patch => setCondition(ruleIndex, conditionIndex, patch), () => removeCondition(ruleIndex, conditionIndex), `selling-condition-${ruleIndex}-${conditionIndex}`)}
            </div>)}</div>
          </div>
          <div className="rounded-md border border-emerald-100 bg-emerald-50/35 p-2.5 dark:border-emerald-950 dark:bg-emerald-950/20">
            <div className="mb-2 flex items-center justify-between"><div><span className="text-[10px] font-semibold uppercase tracking-wide text-emerald-700 dark:text-emerald-300">{t("Charge caller")}</span><p className="text-[10px] text-muted-foreground">{t("Every matching charge is added to the selling price.")}</p></div><Button variant="ghost" size="sm" className="h-7 px-2 text-[10px]" onClick={() => addCharge(ruleIndex)}><Plus className="mr-1 h-3 w-3" />{t("Charge")}</Button></div>
            <div className="space-y-2">{rule.charges.map((charge, chargeIndex) => {
              const option = SELLING_CHARGE_UNIT_OPTIONS.find(item => item.value === charge.unit) ?? SELLING_CHARGE_UNIT_OPTIONS[0]
              return <div key={chargeIndex} className="overflow-hidden rounded-md border bg-background shadow-sm">
                <div className="grid grid-cols-[1.1fr_1fr_28px] items-center gap-1.5 p-1.5">
                  <Select value={charge.unit} onValueChange={value => setCharge(ruleIndex, chargeIndex, { unit: String(value) as ChargeUnit, ...(value === "parameter_items" ? {} : { parameter_path: "", included_units: "0" }) })} items={SELLING_CHARGE_UNIT_OPTIONS.map(item => ({ value: item.value, label: t(item.label) }))}><SelectTrigger className="h-8 text-xs"><SelectValue /></SelectTrigger><SelectContent>{SELLING_CHARGE_UNIT_OPTIONS.map(item => <SelectItem key={item.value} value={item.value}>{t(item.label)}</SelectItem>)}</SelectContent></Select>
                  <div className="relative"><Input type="number" min="0" step="0.000001" value={charge.price} onChange={event => setCharge(ruleIndex, chargeIndex, { price: event.target.value })} placeholder={charge.unit === "cached_input_tokens" ? t("Same as input") : t("Not set")} className="h-8 pr-16 tabular-nums" /><span className="pointer-events-none absolute inset-y-0 right-2 flex items-center text-[9px] text-muted-foreground">{t(option.suffix)}</span></div>
                  <Button variant="ghost" size="icon" className="h-7 w-7" aria-label="Remove charge" onClick={() => setRule(ruleIndex, { charges: rule.charges.filter((_, index) => index !== chargeIndex) })}><X className="h-3.5 w-3.5 text-muted-foreground" /></Button>
                </div>
                {charge.unit === "parameter_items" && <div className="grid grid-cols-[minmax(0,1.7fr)_minmax(72px,.7fr)] gap-1.5 border-t border-emerald-100 bg-emerald-50/35 p-1.5 dark:border-emerald-950 dark:bg-emerald-950/20"><div className="grid gap-1"><span className="text-[9px] font-medium text-muted-foreground">{t("Array parameter path")}</span><Input value={charge.parameter_path} onChange={event => setCharge(ruleIndex, chargeIndex, { parameter_path: event.target.value })} placeholder="reference_image_urls" className="h-8 font-mono text-[11px]" /></div><div className="grid gap-1"><span className="text-[9px] font-medium text-muted-foreground">{t("Free items")}</span><Input type="number" min="0" step="1" value={charge.included_units} onChange={event => setCharge(ruleIndex, chargeIndex, { included_units: event.target.value })} className="h-8 tabular-nums" /></div></div>}
                <div className="border-t border-emerald-100 p-1.5 dark:border-emerald-950">
                  <div className="flex items-center justify-between"><span className="text-[9px] font-medium text-muted-foreground">{charge.conditions.length ? t("Applies when") : t("Always applies")}</span><div className="flex items-center gap-1">{charge.conditions.length > 1 && <Select value={charge.condition_logic} onValueChange={value => setCharge(ruleIndex, chargeIndex, { condition_logic: String(value) as ConditionLogic })} items={[{ value: "all", label: t("All (AND)") }, { value: "any", label: t("Any (OR)") }]}><SelectTrigger className="h-6 w-[88px] text-[9px]"><SelectValue /></SelectTrigger><SelectContent><SelectItem value="all">{t("All (AND)")}</SelectItem><SelectItem value="any">{t("Any (OR)")}</SelectItem></SelectContent></Select>}<Button variant="ghost" size="sm" className="h-6 px-1.5 text-[10px]" onClick={() => setCharge(ruleIndex, chargeIndex, { conditions: [...charge.conditions, { key: "", operator: "equals", value: "" }] })}><Plus className="mr-1 h-3 w-3" />{t("Price condition")}</Button></div></div>
                  <div className="mt-1.5 space-y-1.5">{charge.conditions.map((condition, conditionIndex) => <div key={conditionIndex}>{conditionIndex > 0 && <div className="mb-1 text-center font-mono text-[8px] font-bold text-emerald-600">{t(charge.condition_logic === "any" ? "OR" : "AND")}</div>}{renderCondition(condition, patch => setChargeCondition(ruleIndex, chargeIndex, conditionIndex, patch), () => { const conditions = charge.conditions.filter((_, index) => index !== conditionIndex); setCharge(ruleIndex, chargeIndex, { conditions, ...(conditions.length ? {} : { condition_logic: "all" }) }) }, `selling-charge-condition-${ruleIndex}-${chargeIndex}-${conditionIndex}`)}</div>)}</div>
                </div>
              </div>
            })}</div>
          </div>
        </div>
      </div>)}
      {rules.length > 0 && <div className="rounded-md bg-amber-50 px-3 py-2 text-xs leading-5 text-amber-800 dark:bg-amber-950/30 dark:text-amber-300">{rules.some(rule => rule.conditions.length === 0) ? t("The final default selling rule handles requests that do not match an earlier rule.") : t("There is no default selling rule. Unmatched requests are rejected before a task is created or a provider is called.")}</div>}
    </div>
  </div>
}
