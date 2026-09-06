// API types

export interface Provider {
  id: number
  name: string
  display_name: string
  type: number // includes built-ins such as OpenAI, fal.ai, Tavily, Exa and SearXNG
  api_type: string // "openai" or "anthropic"
  base_url: string
  models: string[] // ["display_name:model_id"] or ["model_id"]
  status: number // 1=enabled, 0=disabled
  priority: number
  weight: number
  openrouter_order: string[]
  openrouter_only: string[]
  openrouter_ignore: string[]
  openrouter_allow_fallbacks: boolean | null
  created_at: string
  updated_at: string
}

export interface CreateProviderRequest {
  name: string
  display_name?: string
  type: number
  api_type?: string
  key: string
  base_url?: string
  models?: string[]
  priority?: number
  weight?: number
  openrouter_order?: string[]
  openrouter_only?: string[]
  openrouter_ignore?: string[]
  openrouter_allow_fallbacks?: boolean
}

export interface UpdateProviderRequest {
  name?: string
  display_name?: string
  type?: number
  api_type?: string
  key?: string
  base_url?: string
  models?: string[]
  status?: number
  priority?: number
  weight?: number
  openrouter_order?: string[]
  openrouter_only?: string[]
  openrouter_ignore?: string[]
  openrouter_allow_fallbacks?: boolean
}

export interface ApiKey {
  id: number
  user_id: number
  name: string
  key: string // sk-xxx
  status: number // 1=enabled, 0=disabled
  expired_at: string | null
  limit_micro_usd: number // 0=unlimited
  spent_micro_usd: number
  last_used_at: string | null
  wallet_balance_micro_usd: number
  created_at: string
  updated_at: string
}

export interface CreateApiKeyRequest {
  name: string
  limit_micro_usd?: number
  expired_at?: string | null
}

export interface UpdateApiKeyRequest {
  name?: string
  status?: number
}

export interface Wallet {
  id: number
  user_id: number
  balance_micro_usd: number
  created_at: string
  updated_at: string
}

export interface WalletTransaction {
  id: number
  wallet_id: number
  user_id: number
  api_key_id: number
  type: "redemption" | "usage" | "admin_credit"
  amount_micro_usd: number
  balance_after_micro_usd: number
  call_log_id?: number
  redemption_code_id?: number
  note: string
  created_at: string
}

export type WalletActivityFilter = "all" | "income" | "expense"

export interface RedemptionCode {
  id: number
  code_preview: string
  code?: string
  amount_micro_usd: number
  status: number
  redeemed_by_api_key_id: number | null
  redeemed_by_user_id: number | null
  redeemed_at: string | null
  created_at: string
}

export interface User {
  id: number
  name: string
  username: string
  status: number
  is_admin: boolean
  user_group_id: number | null
  user_group?: UserGroup | null
  wallet_balance_micro_usd: number
  created_at: string
  updated_at: string
}

export interface UserGroupModel {
  id: number
  user_group_id: number
  model_name: string
  created_at: string
}

export interface UserGroup {
  id: number
  name: string
  markup_bps: number
  models: UserGroupModel[]
  user_count: number
  created_at: string
  updated_at: string
}

export interface UserGroupRequest {
  name: string
  markup_bps: number
  model_names: string[]
}

export interface TestProviderRequest {
  type?: number
  api_type: string
  key: string
  provider_id?: number
  base_url?: string
  models: string[]
  model_type?: string // "chat", "image", "video", "audio", "music", "search" or "fetch"
  runtime_type?: "sandbox"
  runtime_ref?: string
  openrouter_order?: string[]
  openrouter_only?: string[]
  openrouter_ignore?: string[]
  openrouter_allow_fallbacks?: boolean
}

export interface TestResult {
  model: string
  success: boolean
  error?: string
  warning?: string // passed, but something is worth a second look
}

export interface TestProviderResponse {
  results: TestResult[]
  total: number
  passed: number
  failed: number
}

export interface CallLog {
  id: number
  model: string
  route_name: string
  upstream_model: string
  provider_id: number
  provider_name: string
  api_key_id: number
  api_key_name: string
  app_name: string
  app_url: string
  call_type: string // includes "search" and "fetch"
  request_id: string
  stream: boolean
  async: boolean
  first_token_ms: number
  image_count: number
  image_price_micro_usd: number
  video_count: number
  video_seconds: number
  video_price_micro_usd: number
  video_price_micro_usd_per_second: number
  pricing_rule: string
  pricing_params: string
  pricing_rates: string
  pricing_usage: string
  selling_pricing_rule: string
  selling_pricing_params: string
  selling_pricing_rates: string
  selling_pricing_usage: string
  audio_count: number
  audio_seconds: number
  audio_price_micro_usd: number
  audio_price_micro_usd_per_second: number
  music_count: number
  music_seconds: number
  music_price_micro_usd: number
  music_price_micro_usd_per_second: number
  billing_mode: string
  credits: number
  credits_estimated: boolean
  credit_price_micro_usd_per_k: number
  prompt_tokens: number
  cached_tokens: number
  completion_tokens: number
  total_tokens: number
  input_price_micro_usd_per_m: number
  output_price_micro_usd_per_m: number
  markup_bps: number
  user_group_id: number
  user_group_name: string
  user_group_markup_bps: number
  cost_micro_usd: number
  charged_micro_usd: number
  duration_ms: number
  tokens_per_second: number
  finish_reason: string
  status: string // "success" or "error"
  error_message: string
  created_at: string
}

// Atomic model: one concrete upstream model on one provider, with cost
// prices and optional extra request params. Routing lives on ModelRoute.
export interface ProviderModel {
  id: number
  provider_id: number
  provider: Provider
  name: string // required, unique per provider
  display_name: string // optional human-friendly label
  upstream_model: string
  edit_upstream_model: string // optional image-to-image / image-to-video / audio-to-audio model id (e.g. fal's ".../edit")
  model_type: string // includes "search" and "fetch"
  input_price_micro_usd_per_m: number
  output_price_micro_usd_per_m: number
  cached_input_price_micro_usd_per_m: number
  image_price_micro_usd: number
  video_price_micro_usd: number
  video_price_micro_usd_per_second: number
  audio_price_micro_usd: number
  audio_price_micro_usd_per_second: number
  music_price_micro_usd: number
  music_price_micro_usd_per_second: number
  billing_mode: string // "media", "input_characters" or "provider_credits"
  credit_price_micro_usd_per_k: number
  pricing_rules: string
  upstream_variants: string
  extra_params: string
  status: number
  created_at: string
  updated_at: string
}

export type ProviderModelRequest = Omit<ProviderModel, "id" | "provider" | "created_at" | "updated_at">

export interface ModelRouteMember {
  id: number
  model_route_id: number
  provider_model_id: number
  provider_model: ProviderModel
  priority: number
  weight: number
  status: number
}

// Public model: the name callers use, selling prices, and the atomic models
// it load-balances across
export interface ModelRoute {
  id: number
  public_model: string
  display_name: string // optional human-friendly label
  model_type: string // "chat", "image", "video", "audio" or "music"
  input_price_micro_usd_per_m: number
  output_price_micro_usd_per_m: number
  cached_input_price_micro_usd_per_m: number
  image_price_micro_usd: number
  video_price_micro_usd: number
  video_price_micro_usd_per_second: number
  audio_price_micro_usd: number
  audio_price_micro_usd_per_second: number
  music_price_micro_usd: number
  music_price_micro_usd_per_second: number
  pricing_rules: string
  markup_bps: number
  status: number
  members: ModelRouteMember[]
  created_at: string
  updated_at: string
}

export interface RouteMemberRequest {
  provider_model_id: number
  priority: number
  weight: number
  status?: number
}

export interface RouteRequest {
  public_model: string
  display_name: string
  model_type: string
  input_price_micro_usd_per_m: number
  output_price_micro_usd_per_m: number
  cached_input_price_micro_usd_per_m: number
  image_price_micro_usd: number
  video_price_micro_usd: number
  video_price_micro_usd_per_second: number
  audio_price_micro_usd: number
  audio_price_micro_usd_per_second: number
  music_price_micro_usd: number
  music_price_micro_usd_per_second: number
  pricing_rules: string
  markup_bps: number
  status?: number
  members: RouteMemberRequest[]
}

export type RuntimeType = "sandbox" | "browser"

export interface RuntimeProfile {
  id: number
  name: string
  display_name: string
  runtime_type: RuntimeType
  provider_id: number
  provider: Provider
  runtime_ref: string
  capabilities: string[]
  default_params: string
  cost_micro_usd_per_request: number
  cost_micro_usd_per_second: number
  status: number
  created_at: string
  updated_at: string
}

export interface RuntimeProfileRequest {
  name: string
  display_name: string
  runtime_type: RuntimeType
  provider_id: number
  runtime_ref: string
  capabilities: string[]
  default_params: string
  cost_micro_usd_per_request: number
  cost_micro_usd_per_second: number
  status?: number
}

export interface RuntimeRouteMember {
  id: number
  runtime_route_id: number
  runtime_profile_id: number
  runtime_profile: RuntimeProfile
  priority: number
  weight: number
  status: number
}

export interface RuntimeRoute {
  id: number
  name: string
  display_name: string
  runtime_type: RuntimeType
  price_micro_usd_per_request: number
  price_micro_usd_per_second: number
  markup_bps: number
  use_markup: boolean
  status: number
  members: RuntimeRouteMember[]
  created_at: string
  updated_at: string
}

export interface RuntimeRouteRequest {
  name: string
  display_name: string
  runtime_type: RuntimeType
  price_micro_usd_per_request: number
  price_micro_usd_per_second: number
  markup_bps: number
  use_markup: boolean
  status?: number
  members: Array<{ runtime_profile_id: number; priority: number; weight: number; status?: number }>
}

export interface ListLogsResponse {
  data: CallLog[]
  total: number
}

// Auth helpers

const SESSION_TOKEN_STORAGE = "grouter_session_token"

export function getSessionToken(): string | null {
  return localStorage.getItem(SESSION_TOKEN_STORAGE)
}

export function setSessionToken(token: string): void {
  localStorage.setItem(SESSION_TOKEN_STORAGE, token)
}

export function clearSessionToken(): void {
  localStorage.removeItem(SESSION_TOKEN_STORAGE)
}

// Internal fetch wrapper

async function apiFetch<T>(
  path: string,
  options: RequestInit = {}
): Promise<T> {
  const key = getSessionToken()
  const headers: Record<string, string> = {
    "Content-Type": "application/json",
    ...(options.headers as Record<string, string>),
  }
  if (key) {
    headers["Authorization"] = `Bearer ${key}`
  }

  const res = await fetch(path, {
    ...options,
    headers,
  })

  if (!res.ok) {
    if (res.status === 401) window.dispatchEvent(new Event("grouter:session-expired"))
    const body = await res.text()
    throw new Error(`API error ${res.status}: ${body}`)
  }

  // For 204 No Content (e.g. DELETE)
  if (res.status === 204) {
    return undefined as T
  }

  return res.json()
}

// Auth

export async function getRuntimeMeta(): Promise<{ api_base_url: string }> {
  const res = await fetch("/api/meta")
  if (!res.ok) throw new Error("Unable to load API endpoint configuration.")
  return res.json()
}

export async function login(username: string, password: string): Promise<{ token: string; user: User }> {
  const res = await fetch("/api/auth/login", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ username, password }),
  })
  if (!res.ok) throw new Error(res.status === 401 ? "Invalid username or password." : "Unable to sign in.")
  return res.json()
}

export async function getCurrentUser(): Promise<User> {
  const res = await apiFetch<{ data: User }>("/api/auth/me")
  return res.data
}

export async function logoutSession(): Promise<void> {
  await apiFetch<void>("/api/auth/logout", { method: "POST" })
}

export async function changePassword(currentPassword: string, newPassword: string): Promise<void> {
  await apiFetch<void>("/api/auth/password", {
    method: "PUT",
    body: JSON.stringify({ current_password: currentPassword, new_password: newPassword }),
  })
}

// Providers

export async function listProviders(): Promise<Provider[]> {
  const res = await apiFetch<{ data: Provider[] }>("/api/providers")
  return res.data ?? []
}

export async function getProvider(id: number): Promise<Provider> {
  const res = await apiFetch<{ data: Provider }>(`/api/providers/${id}`)
  return res.data
}

export async function createProvider(
  req: CreateProviderRequest
): Promise<Provider> {
  const res = await apiFetch<{ data: Provider }>("/api/providers", {
    method: "POST",
    body: JSON.stringify(req),
  })
  return res.data
}

export async function updateProvider(
  id: number,
  req: UpdateProviderRequest
): Promise<Provider> {
  const res = await apiFetch<{ data: Provider }>(`/api/providers/${id}`, {
    method: "PUT",
    body: JSON.stringify(req),
  })
  return res.data
}

export async function deleteProvider(id: number): Promise<void> {
  return apiFetch<void>(`/api/providers/${id}`, {
    method: "DELETE",
  })
}

export async function testProvider(
  req: TestProviderRequest
): Promise<TestProviderResponse> {
  return apiFetch<TestProviderResponse>("/api/providers/test", {
    method: "POST",
    body: JSON.stringify(req),
  })
}

export async function listRoutes(): Promise<ModelRoute[]> {
  const res = await apiFetch<{ data: ModelRoute[] }>("/api/routes")
  return res.data || []
}

export async function createRoute(req: RouteRequest): Promise<ModelRoute> {
  const res = await apiFetch<{ data: ModelRoute }>("/api/routes", { method: "POST", body: JSON.stringify(req) })
  return res.data
}

export async function updateRoute(id: number, req: RouteRequest): Promise<ModelRoute> {
  const res = await apiFetch<{ data: ModelRoute }>(`/api/routes/${id}`, { method: "PUT", body: JSON.stringify(req) })
  return res.data
}

export async function deleteRoute(id: number): Promise<void> {
  await apiFetch(`/api/routes/${id}`, { method: "DELETE" })
}

export async function listRuntimeProfiles(): Promise<RuntimeProfile[]> {
  const res = await apiFetch<{ data: RuntimeProfile[] }>("/api/runtime-profiles")
  return res.data ?? []
}

export async function createRuntimeProfile(req: RuntimeProfileRequest): Promise<RuntimeProfile> {
  const res = await apiFetch<{ data: RuntimeProfile }>("/api/runtime-profiles", { method: "POST", body: JSON.stringify(req) })
  return res.data
}

export async function updateRuntimeProfile(id: number, req: RuntimeProfileRequest): Promise<RuntimeProfile> {
  const res = await apiFetch<{ data: RuntimeProfile }>(`/api/runtime-profiles/${id}`, { method: "PUT", body: JSON.stringify(req) })
  return res.data
}

export async function deleteRuntimeProfile(id: number): Promise<void> {
  await apiFetch(`/api/runtime-profiles/${id}`, { method: "DELETE" })
}

export async function listRuntimeRoutes(): Promise<RuntimeRoute[]> {
  const res = await apiFetch<{ data: RuntimeRoute[] }>("/api/runtime-routes")
  return res.data ?? []
}

export async function createRuntimeRoute(req: RuntimeRouteRequest): Promise<RuntimeRoute> {
  const res = await apiFetch<{ data: RuntimeRoute }>("/api/runtime-routes", { method: "POST", body: JSON.stringify(req) })
  return res.data
}

export async function updateRuntimeRoute(id: number, req: RuntimeRouteRequest): Promise<RuntimeRoute> {
  const res = await apiFetch<{ data: RuntimeRoute }>(`/api/runtime-routes/${id}`, { method: "PUT", body: JSON.stringify(req) })
  return res.data
}

export async function deleteRuntimeRoute(id: number): Promise<void> {
  await apiFetch(`/api/runtime-routes/${id}`, { method: "DELETE" })
}

export async function listProviderModels(): Promise<ProviderModel[]> {
  const res = await apiFetch<{ data: ProviderModel[] }>("/api/models")
  return res.data ?? []
}

export async function createProviderModel(req: ProviderModelRequest): Promise<ProviderModel> {
  const res = await apiFetch<{ data: ProviderModel }>("/api/models", { method: "POST", body: JSON.stringify(req) })
  return res.data
}

export async function updateProviderModel(id: number, req: ProviderModelRequest): Promise<ProviderModel> {
  const res = await apiFetch<{ data: ProviderModel }>(`/api/models/${id}`, { method: "PUT", body: JSON.stringify(req) })
  return res.data
}

export async function deleteProviderModel(id: number): Promise<void> {
  return apiFetch<void>(`/api/models/${id}`, { method: "DELETE" })
}

// API Keys

export async function listApiKeys(): Promise<ApiKey[]> {
  const res = await apiFetch<{ data: ApiKey[] }>("/api/apikeys")
  return res.data ?? []
}

export async function getApiKey(id: number): Promise<ApiKey> {
  const res = await apiFetch<{ data: ApiKey }>(`/api/apikeys/${id}`)
  return res.data
}

export async function createApiKey(req: CreateApiKeyRequest): Promise<ApiKey> {
  const res = await apiFetch<{ data: ApiKey }>("/api/apikeys", {
    method: "POST",
    body: JSON.stringify(req),
  })
  return res.data
}

export async function updateApiKey(
  id: number,
  req: UpdateApiKeyRequest
): Promise<ApiKey> {
  const res = await apiFetch<{ data: ApiKey }>(`/api/apikeys/${id}`, {
    method: "PUT",
    body: JSON.stringify(req),
  })
  return res.data
}

export async function deleteApiKey(id: number): Promise<void> {
  return apiFetch<void>(`/api/apikeys/${id}`, {
    method: "DELETE",
  })
}

// Billing

export async function listRedemptionCodes(): Promise<RedemptionCode[]> {
  const res = await apiFetch<{ data: RedemptionCode[] }>("/api/redemption-codes")
  return res.data ?? []
}

export async function createRedemptionCode(amountMicroUSD: number): Promise<RedemptionCode> {
  const res = await apiFetch<{ data: RedemptionCode }>("/api/redemption-codes", {
    method: "POST",
    body: JSON.stringify({ amount_micro_usd: amountMicroUSD }),
  })
  return res.data
}

export async function listUsers(): Promise<User[]> {
  const res = await apiFetch<{ data: User[] }>("/api/users")
  return res.data ?? []
}

export async function createUser(username: string, password: string, userGroupID: number | null = null): Promise<User> {
  const res = await apiFetch<{ data: User }>("/api/users", {
    method: "POST",
    body: JSON.stringify({ username, password, user_group_id: userGroupID }),
  })
  return res.data
}

export async function updateUserGroup(userID: number, userGroupID: number | null): Promise<User> {
  const res = await apiFetch<{ data: User }>(`/api/users/${userID}/group`, {
    method: "PUT",
    body: JSON.stringify({ user_group_id: userGroupID }),
  })
  return res.data
}

export async function listUserGroups(): Promise<UserGroup[]> {
  const res = await apiFetch<{ data: UserGroup[] }>("/api/user-groups")
  return res.data ?? []
}

export async function createUserGroup(req: UserGroupRequest): Promise<UserGroup> {
  const res = await apiFetch<{ data: UserGroup }>("/api/user-groups", {
    method: "POST",
    body: JSON.stringify(req),
  })
  return res.data
}

export async function updateUserGroupDefinition(id: number, req: UserGroupRequest): Promise<UserGroup> {
  const res = await apiFetch<{ data: UserGroup }>(`/api/user-groups/${id}`, {
    method: "PUT",
    body: JSON.stringify(req),
  })
  return res.data
}

export async function deleteUserGroup(id: number): Promise<void> {
  return apiFetch<void>(`/api/user-groups/${id}`, { method: "DELETE" })
}

export async function creditUser(userID: number, amountMicroUSD: number, note: string): Promise<Wallet> {
  const res = await apiFetch<{ data: Wallet }>(`/api/users/${userID}/credit`, {
    method: "POST",
    body: JSON.stringify({ amount_micro_usd: amountMicroUSD, note }),
  })
  return res.data
}

export async function getUserWallet(
  userID: number,
  limit = 20,
  offset = 0,
  filter: WalletActivityFilter = "all"
): Promise<{ data: Wallet; transactions: WalletTransaction[]; total: number }> {
  const params = new URLSearchParams({ limit: String(limit), offset: String(offset) })
  if (filter !== "all") params.set("filter", filter)
  return apiFetch<{ data: Wallet; transactions: WalletTransaction[]; total: number }>(`/api/users/${userID}/wallet?${params}`)
}

export async function getMyWallet(
  limit = 20,
  offset = 0,
  filter: WalletActivityFilter = "all"
): Promise<{ data: Wallet; transactions: WalletTransaction[]; total: number }> {
  const params = new URLSearchParams({ limit: String(limit), offset: String(offset) })
  if (filter !== "all") params.set("filter", filter)
  return apiFetch(`/api/wallet?${params}`)
}

export async function redeemWallet(code: string): Promise<Wallet> {
  const res = await apiFetch<{ data: Wallet }>("/api/wallet/redeem", {
    method: "POST",
    body: JSON.stringify({ code }),
  })
  return res.data
}

export interface PlaygroundModel { name: string; type: string; source: "route" | "model" }

export async function listPlaygroundModels(includeAll = false): Promise<PlaygroundModel[]> {
  const res = await apiFetch<{ data: PlaygroundModel[] }>(`/api/playground/models${includeAll ? "?all=true" : ""}`)
  return res.data ?? []
}

// Logs

export async function listCallLogs(
  limit: number,
  offset: number
): Promise<ListLogsResponse> {
  return apiFetch<ListLogsResponse>(
    `/api/logs?limit=${limit}&offset=${offset}`
  )
}

// Settings

export interface StorageSettings {
  endpoint: string
  region: string
  bucket: string
  access_key_id: string
  secret_access_key_set: boolean
  public_base_url: string
  path_prefix: string
  enabled: boolean
}

export interface StorageSettingsRequest {
  endpoint: string
  region: string
  bucket: string
  access_key_id: string
  secret_access_key?: string // empty keeps the stored secret
  public_base_url: string
  path_prefix: string
}

export async function getStorageSettings(): Promise<StorageSettings> {
  const res = await apiFetch<{ data: StorageSettings }>("/api/settings/storage")
  return res.data
}

export async function updateStorageSettings(req: StorageSettingsRequest): Promise<StorageSettings> {
  const res = await apiFetch<{ data: StorageSettings }>("/api/settings/storage", {
    method: "PUT",
    body: JSON.stringify(req),
  })
  return res.data
}

export async function testStorageSettings(): Promise<{ url: string }> {
  const res = await apiFetch<{ data: { url: string } }>("/api/settings/storage/test", { method: "POST" })
  return res.data
}
