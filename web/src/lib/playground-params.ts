// Request parameters the API docs list for each model type, used to seed the
// playground's params panel when the selected model's type changes. A value
// is filled in only where it matches what the gateway or upstream would do
// anyway; the rest start empty with an example as placeholder, and empty
// rows are left out of the request. Descriptions are the docs page's own
// translation keys.

export interface PlaygroundParamPreset {
  key: string
  value?: string
  placeholder: string
  description: string
}

export const PLAYGROUND_PARAM_PRESETS: Record<string, PlaygroundParamPreset[]> = {
  chat: [
    { key: "temperature", value: "1", placeholder: "1", description: "Standard sampling parameters, forwarded to the upstream as-is." },
    { key: "max_tokens", placeholder: "4096", description: "Standard sampling parameters, forwarded to the upstream as-is." },
    { key: "top_p", placeholder: "1", description: "Standard sampling parameters, forwarded to the upstream as-is." },
    { key: "stop", placeholder: '["\\n\\n"]', description: "Standard sampling parameters, forwarded to the upstream as-is." },
    { key: "prompt_cache_key", placeholder: "session-1", description: "OpenAI-compatible cache key; also keeps routing affinity when possible." },
  ],
  image: [
    { key: "n", value: "1", placeholder: "1", description: "Number of images to generate when the selected model supports it." },
    { key: "size", placeholder: "1024x1024", description: "Standard image controls, available to routing and pricing rules." },
    { key: "quality", placeholder: "auto", description: "Standard image controls, available to routing and pricing rules." },
    { key: "output_format", placeholder: "png", description: "Requested response representation or image file format." },
    { key: "background", placeholder: "auto", description: "OpenAI-compatible background and moderation controls." },
    { key: "image", placeholder: "https://…/source.png", description: "Source image for image-to-image requests: an http(s) URL or a base64 data URI." },
  ],
  video: [
    { key: "duration", placeholder: "8", description: 'Clip length in seconds, e.g. "8". When omitted, the selected model\'s configured duration default is used.' },
    { key: "aspect_ratio", placeholder: "16:9", description: 'Provider-neutral frame ratio such as "16:9". When both size and aspect_ratio are present, aspect_ratio wins.' },
    { key: "resolution", placeholder: "720p", description: 'Provider quality tier such as "768p" or "2K". Available to model cost and route selling-price rules, then forwarded to the provider.' },
    { key: "generate_audio", placeholder: "true", description: "Ask the model to generate synchronized audio when supported. Available to model cost and route selling-price rules." },
    { key: "first_image_url", placeholder: "https://…/first.png", description: "First frame for image-to-video: an http(s) URL or base64 data URI." },
    { key: "last_image_url", placeholder: "https://…/last.png", description: "Optional last frame. It requires first_image_url." },
    { key: "reference_image_urls", placeholder: '["https://…/ref.png"]', description: "Reference images for identity, subject, or style conditioning." },
    { key: "seed", placeholder: "42", description: "Optional standard controls, forwarded when supported by the selected model." },
  ],
  audio: [
    { key: "voice", placeholder: "alloy", description: "Speaker name or voice ID for speech and voice-cloning models." },
    { key: "speed", placeholder: "1", description: "Speaking speed from 0.25 to 4.0, when supported." },
    { key: "instructions", placeholder: "Calm and warm", description: "Optional speaking-style direction for speech models." },
    { key: "duration", placeholder: "10", description: 'Length in seconds, e.g. "10". When omitted, the selected model\'s configured duration default is used.' },
    { key: "response_format", placeholder: "mp3", description: 'Output container, e.g. "mp3" or "wav", when the model supports choosing.' },
    { key: "audio", placeholder: "https://…/reference.mp3", description: "Reference track for continuation, cover and voice cloning: an http(s) URL or a base64 data URI." },
  ],
  music: [
    { key: "lyrics", placeholder: "[Verse] …", description: "Lyrics for models that accept words separately from the style prompt." },
    { key: "instrumental", value: "false", placeholder: "false", description: "Ask the model to generate a track without vocals." },
    { key: "duration", placeholder: "30", description: 'Length in seconds, e.g. "30". When omitted, the selected model\'s configured duration default is used.' },
    { key: "response_format", placeholder: "mp3", description: 'Output container, e.g. "mp3" or "wav", when the model supports choosing.' },
    { key: "audio", placeholder: "https://…/reference.mp3", description: "Reference audio for continuation, cover or style conditioning." },
  ],
}

export const playgroundParamPresets = (modelType: string) => PLAYGROUND_PARAM_PRESETS[modelType] ?? []
