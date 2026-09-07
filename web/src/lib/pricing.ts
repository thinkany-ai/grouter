// Price and model-type helpers shared by the Models and Routes pages, which
// configure the same fields from opposite ends (cost vs selling price).

// Prices are stored as micro-USD integers and edited in plain dollars.
export const usdToMicro = (value: string) => Math.round((Number(value) || 0) * 1_000_000)
export const microToUSD = (value: number) =>
  (value / 1_000_000).toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 6 })

// Labels are translation keys; the pages run them through t().
export const MODEL_TYPE_OPTIONS = [
  { value: "chat", label: "Text generation" },
  { value: "image", label: "Image generation" },
  { value: "video", label: "Video generation" },
  { value: "audio", label: "Audio generation" },
  { value: "music", label: "Music generation" },
  { value: "search", label: "Web search" },
  { value: "fetch", label: "Web fetch" },
  { value: "sandbox", label: "Cloud sandbox" },
  { value: "browser", label: "Browser automation" },
]

// Video, audio and music are configured identically — a price per generated
// file plus one per second of output — so the forms carry a single pair of
// media price inputs and this table maps them onto each type's own columns.
// unit names the file in price labels; hint is the translation key for the
// per-second explanation shown under the inputs.
export const MEDIA_PRICE_FIELDS = {
  video: {
    perFile: "video_price_micro_usd",
    perSecond: "video_price_micro_usd_per_second",
    unit: "clip",
    priceLabel: "Price $ / video",
    costLabel: "Cost $ / video",
  },
  audio: {
    perFile: "audio_price_micro_usd",
    perSecond: "audio_price_micro_usd_per_second",
    unit: "file",
    priceLabel: "Price $ / audio file",
    costLabel: "Cost $ / audio file",
  },
  music: {
    perFile: "music_price_micro_usd",
    perSecond: "music_price_micro_usd_per_second",
    unit: "track",
    priceLabel: "Price $ / track",
    costLabel: "Cost $ / track",
  },
} as const

export type MediaModelType = keyof typeof MEDIA_PRICE_FIELDS

// isMediaType reports whether a model type is priced per file + per second.
export const isMediaType = (type: string): type is MediaModelType => type in MEDIA_PRICE_FIELDS

// All media price columns, used to zero the families a row is not.
const emptyMediaPrices = {
  video_price_micro_usd: 0,
  video_price_micro_usd_per_second: 0,
  audio_price_micro_usd: 0,
  audio_price_micro_usd_per_second: 0,
  music_price_micro_usd: 0,
  music_price_micro_usd_per_second: 0,
}

export type MediaPrices = typeof emptyMediaPrices

// readMediaPrices pulls the per-file and per-second prices of a model or
// route's own media type off the row.
export const readMediaPrices = (row: Partial<MediaPrices>, type: string): [number, number] => {
  if (!isMediaType(type)) return [0, 0]
  const fields = MEDIA_PRICE_FIELDS[type]
  return [row[fields.perFile] ?? 0, row[fields.perSecond] ?? 0]
}

// mediaPricePayload writes the edited prices into the columns of the selected
// type. Only that type's columns are ever billed, so the other families are
// carried over from the row being edited rather than zeroed — flipping a
// model's type and saving must not throw away the price it had before.
export const mediaPricePayload = (
  type: string,
  perFile: number,
  perSecond: number,
  current?: Partial<MediaPrices>
): MediaPrices => {
  const payload = { ...emptyMediaPrices }
  for (const key of Object.keys(emptyMediaPrices) as (keyof MediaPrices)[]) {
    payload[key] = current?.[key] ?? 0
  }
  if (isMediaType(type)) {
    const fields = MEDIA_PRICE_FIELDS[type]
    payload[fields.perFile] = perFile
    payload[fields.perSecond] = perSecond
  }
  return payload
}

// mediaPriceLabel renders a media row's price. These models bill per file, per
// second of output, or both, so only the configured parts are shown.
export const mediaPriceLabel = (row: Partial<MediaPrices>, type: string) => {
  if (!isMediaType(type)) return ""
  const [perFile, perSecond] = readMediaPrices(row, type)
  const parts: string[] = []
  if (perFile > 0 || perSecond === 0) parts.push(`$${microToUSD(perFile)} / ${MEDIA_PRICE_FIELDS[type].unit}`)
  if (perSecond > 0) parts.push(`$${microToUSD(perSecond)} / s`)
  return parts.join(" + ")
}
