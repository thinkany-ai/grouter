import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react"

export type Language = "en" | "zh-CN"

const STORAGE_KEY = "grouter-language"

const zhCN: Record<string, string> = {
  "Settings": "设置", "Account": "账户", "General": "通用", "About": "关于",
  "Theme": "主题", "Language": "语言", "Light": "浅色", "Dark": "深色", "System": "跟随系统",
  "English": "English", "Simplified Chinese": "简体中文", "User": "用户",
  "Appearance and per-device preferences.": "外观与当前设备偏好设置。",
  "Choose the dashboard color scheme. System follows your OS.": "选择控制台配色，跟随系统会使用操作系统设置。",
  "Choose the language used across the dashboard.": "选择控制台使用的界面语言。",
  "Your profile and access level.": "你的账户信息和访问权限。",
  "Administration": "管理", "Workspace": "工作区", "Overview": "概览", "Playground": "调试台",
  "API Keys": "API 密钥", "Logs": "日志", "Wallet": "钱包", "Providers": "服务商",
  "Models": "模型", "Routes": "路由", "Users": "用户", "Redemption Codes": "兑换码",
  "Log out": "退出登录", "Administrator": "管理员", "Member": "普通用户",
  "Available balance": "可用余额", "All": "全部", "Income": "收入", "Expenses": "支出",
  "Date": "日期", "Type": "类型", "Amount": "金额", "Balance after": "变动后余额",
  "API Key": "API 密钥", "Reference / note": "关联 / 备注", "Redeem code": "兑换码充值",
  "Track credits and API usage for your account.": "查看账户余额和 API 用量。",
  "Track credits and API usage for each user.": "查看每位用户的余额和 API 用量。",
  "Refresh": "刷新", "Previous": "上一页", "Next": "下一页", "No results": "暂无结果",
  "Showing {start}-{end} of {total}": "显示第 {start}-{end} 条，共 {total} 条",
  "API usage": "API 使用", "Redemption": "兑换码充值", "Admin credit": "管理员充值",
  "Loading wallet activity…": "正在加载钱包流水…", "No wallet transactions yet.": "暂无钱包流水。",
  "Username": "用户名", "Role": "角色", "Close": "关闭",
  "gRouter is a unified AI model gateway.": "gRouter 是统一的 AI 模型网关。",
  "Name": "名称", "Key": "密钥", "Status": "状态", "Usage": "用量", "Expires": "过期时间",
  "Created": "创建时间", "Last used": "最后使用", "Actions": "操作", "Route": "路由", "Model": "模型",
  "Provider": "服务商", "App": "应用", "Input": "输入", "Cache": "缓存", "Output": "输出",
  "Cost": "费用", "Speed": "速度", "Finish Reason": "结束原因", "API Type": "API 类型",
  "Base URL": "基础地址", "Code": "兑换码", "Value": "面值", "Redeemed by": "兑换用户", "Redeemed": "兑换时间",
  "Manage API keys for accessing the router.": "管理用于访问网关的 API 密钥。",
  "View request usage, cost, performance, and status.": "查看请求用量、费用、性能和状态。",
  "Atomic models with cost prices. An enabled model is directly callable by its name; a route with the same name takes precedence.": "管理上游原子模型和成本价；启用的模型可直接按名称调用，同名路由优先。",
  "Aggregate atomic models for load balancing, failover and selling prices. A route overrides the same-named model.": "聚合原子模型，配置负载均衡、故障转移和销售价；路由优先于同名模型。",
  "Add model": "添加模型", "Edit model": "编辑模型",
  "Prices are provider cost in USD. Once enabled, the model is directly callable by this name; create a route only for load balancing or custom selling prices.": "价格为服务商成本价（美元）。启用后即可直接用该名称调用；只有需要负载均衡或自定义销售价时才需创建路由。",
  "Create sign-in accounts and manage their wallet access.": "创建登录账户并管理钱包访问。",
  "Create one-time prepaid codes and track their redemption.": "创建一次性预付兑换码并跟踪兑换状态。",
  "Connect your application to gRouter in a few lines of code.": "只需几行代码即可将应用接入 gRouter。",
  "Send real requests through the relay API to debug models and routes.": "通过转发 API 发送真实请求，调试模型和路由。",
  "Manage upstream API providers and their configurations.": "管理上游 API 服务商及其配置。",
  "Add Provider": "添加服务商", "Add Model": "添加模型",
  "Loading providers…": "正在加载服务商…", "Loading models…": "正在加载模型…",
  'No providers yet. Click "Add Provider" to create one.': "暂无服务商，点击「添加服务商」创建。",
  "No models yet. Add one to make it available to routes.": "暂无模型，添加后即可在路由中使用。",
  "Enabled": "已启用", "Disabled": "已禁用",
  "Create Provider": "创建服务商", "Edit Provider": "编辑服务商", "Delete Provider": "删除服务商",
  "Update the provider configuration.": "更新服务商配置。",
  "Add a new upstream API provider.": "添加新的上游 API 服务商。",
  "Provider Type": "服务商类型", "Provider Name": "服务商名称", "API Base URL": "API 基础地址",
  "My Provider": "我的服务商", "Leave empty to keep current": "留空则保持当前密钥不变",
  "Test model": "测试模型", "Test endpoint:": "测试端点：",
  "Sends one minimal request in the selected API format to verify the key and base URL. Image generation tests produce one real image and may incur upstream cost.": "以所选 API 格式发送一次最小请求，验证密钥和基础地址。图像生成测试会真实生成一张图片，可能产生上游费用。",
  "Test": "测试", "Save": "保存", "Cancel": "取消", "Delete": "删除",
  "Test passed": "测试通过", "Test failed": "测试失败",
  "Enter a model to test": "请输入要测试的模型", "Key is required to test": "测试前请填写密钥",
  "Name is required": "请填写名称", "Key is required": "请填写密钥",
  "Provider created": "服务商已创建", "Provider updated": "服务商已更新", "Provider deleted": "服务商已删除",
  "Provider enabled": "服务商已启用", "Provider disabled": "服务商已禁用",
  "Failed to load providers": "加载服务商失败", "Failed to save provider": "保存服务商失败",
  "Failed to delete provider": "删除服务商失败", "Failed to update status": "更新状态失败",
  'Are you sure you want to delete "{name}"? This action cannot be undone.': "确定要删除「{name}」吗？此操作无法撤销。",
  "Unknown error": "未知错误",
  "optional": "选填",
  "Display name": "显示名称", "Provider model name": "服务商模型名",
  "Text generation": "文本生成", "Image generation": "图像生成",
  "Cost input $ / 1M": "输入成本 $ / 1M", "Cost output $ / 1M": "输出成本 $ / 1M", "Cost $ / image": "成本 $ / 张",
  "Cost cached input $ / 1M": "缓存输入成本 $ / 1M", "Price cached input $ / 1M": "缓存输入价格 $ / 1M",
  "Cached price 0 = cached tokens are billed at the full input price.": "缓存价为 0 时，缓存 token 按全额输入价计费。",
  "Extra params": "额外参数", "merged into the upstream request": "合并进上游请求",
  "Add param": "添加参数", "Param key": "参数名", "Param value": "参数值",
  "No extra params. Requests are forwarded as-is.": "无额外参数，请求将原样转发。",
  "Enabled models are callable and can join routes.": "启用后可直接调用，也可加入路由。",
  "Saving…": "保存中…", "Delete model": "删除模型",
  'Are you sure you want to delete "{name}" from {provider}? This action cannot be undone.': "确定要从 {provider} 删除「{name}」吗？此操作无法撤销。",
  "Model added": "模型已添加", "Model updated": "模型已更新",
  "Failed to load models": "加载模型失败", "Failed to save model": "保存模型失败", "Failed to delete model": "删除模型失败",
  "Name, provider and provider model name are required": "请填写名称、服务商和服务商模型名",
  "Select a provider and enter the provider model name first": "请先选择服务商并填写服务商模型名",
  "Copy model name": "复制模型名", "Copy name": "复制名称", "Copy failed": "复制失败",
  "Add Route": "添加路由", "Add route": "添加路由", "Edit route": "编辑路由", "Delete route": "删除路由",
  "Loading routes…": "正在加载路由…",
  "No routes yet. Add one to expose a public model.": "暂无路由，创建后即可对外提供公共模型。",
  "Price": "价格", "Price input $ / 1M": "输入价格 $ / 1M", "Price output $ / 1M": "输出价格 $ / 1M", "Price $ / image": "价格 $ / 张",
  "Prices are what callers are charged. Higher priority models are tried first; weight balances within a priority.": "价格为向调用方收取的销售价。优先级高的模型先被尝试；同优先级内按权重负载均衡。",
  "No models yet. Add atomic models to serve this route.": "暂无模型，添加原子模型来承载这条路由。",
  "Priority": "优先级", "Weight": "权重",
  "Same priority = weighted load balancing; lower priority = fallback tier.": "相同优先级 = 按权重负载均衡；较低优先级 = 故障转移备选。",
  "Available for routing and the models API.": "启用后参与路由，并出现在模型列表 API 中。",
  "Save route": "保存路由",
  'Are you sure you want to delete route "{name}"? This action cannot be undone.': "确定要删除路由「{name}」吗？此操作无法撤销。",
  "Route added": "路由已添加", "Route updated": "路由已更新",
  "Failed to load routes": "加载路由失败", "Failed to save route": "保存路由失败", "Failed to delete route": "删除路由失败",
  "With all prices at 0, callers are billed at the served model's prices.": "价格全部为 0 时，按实际调用的模型价格计费。",
  "Public model name is required": "请填写公共模型名称",
  "Add at least one model to the route": "请至少为路由添加一个模型",
  "Add user": "添加用户", "Create user": "创建用户",
  "Loading users…": "正在加载用户…", "No users found.": "暂无用户。",
  "Create a login account with its own API keys, logs, and wallet.": "创建一个拥有独立 API 密钥、日志和钱包的登录账户。",
  "Login password": "登录密码", "At least 8 characters": "至少 8 个字符", "Use 8–72 characters.": "使用 8–72 个字符。",
  "Creating…": "创建中…", "User created": "用户已创建", "{name} can now sign in.": "{name} 现在可以登录了。",
  "Failed to load users": "加载用户失败", "Failed to create user": "创建用户失败",
  "Add credit": "充值", "Add wallet credit": "钱包充值", "Select a user": "选择用户",
  "Add funds directly to {name}. This adjustment is recorded in the ledger.": "直接为 {name} 充值，该调整会记录在钱包流水中。",
  "Amount (USD)": "金额（美元）", "Note": "备注", "Manual top-up": "手动充值",
  "Adding…": "充值中…", "Wallet credited": "充值成功", "{amount} was added to {name}.": "已为 {name} 充值 {amount}。",
  "Enter an amount greater than zero": "请输入大于 0 的金额",
  "Failed to load wallet": "加载钱包失败", "Failed to add credit": "充值失败",
  "Redeem credit": "兑换充值", "Redemption code": "兑换码",
  "Enter a one-time redemption code to add funds to your wallet.": "输入一次性兑换码为钱包充值。",
  "Redeeming…": "兑换中…", "Code redeemed": "兑换成功", "Credit was added to your wallet.": "余额已到账。",
  "Redemption failed": "兑换失败",
  "Create code": "创建兑换码", "Create redemption code": "创建兑换码", "Redemption code created": "兑换码已创建",
  "Wallet balance": "钱包总余额", "Available codes": "可用兑换码", "Issued value": "已发行面值", "Redeemed value": "已兑换面值",
  "Loading billing data…": "正在加载兑换码数据…", "No redemption codes yet.": "暂无兑换码。",
  "Available": "可用", "Copied": "已复制", "Copy code": "复制兑换码",
  "Set the USD credit added to the user wallet that redeems this code.": "设置兑换该码时充入用户钱包的美元金额。",
  "Copy this code now. Only its hash is stored, so the full code cannot be shown again.": "请立即复制兑换码。系统只存储其哈希，完整兑换码之后无法再次查看。",
  "One-time code": "一次性兑换码", "Credit amount (USD)": "充值金额（美元）", "Done": "完成",
  "Failed to load billing data": "加载兑换码数据失败", "Failed to create redemption code": "创建兑换码失败",
  "Copy the code manually and try again.": "请手动复制兑换码后重试。",
  "The redemption code could not be copied.": "兑换码复制失败。",
  "Open Playground": "打开调试台", "Create API Key": "创建 API 密钥",
  "Quick start": "快速开始",
  "Choose an API key and model. The examples update automatically.": "选择 API 密钥和模型，示例代码会自动更新。",
  "Copy Base URL": "复制基础地址", "Copy API key": "复制 API 密钥", "Copy": "复制",
  "Loading endpoint…": "正在加载接口地址…",
  "No enabled API key.": "暂无启用的 API 密钥。", "Create one": "去创建",
  "No model is currently available.": "暂无可用模型。",
  "OpenAI-compatible HTTP API": "OpenAI 兼容的 HTTP API",
  "Loading your API setup…": "正在加载你的 API 配置…",
  "The same API key works with OpenAI-compatible SDKs.": "同一个 API 密钥可用于所有 OpenAI 兼容 SDK。",
  "The same API key works with the Anthropic SDK and Claude Code.": "同一个 API 密钥可用于 Anthropic SDK 和 Claude Code。",
  "Image generation is only available on the OpenAI API.": "图像生成仅支持 OpenAI 接口。",
  "Failed to load API setup": "加载 API 配置失败",
  "Recent requests through the relay API.": "最近经由转发 API 的请求。",
  "Loading logs…": "正在加载日志…", "No requests logged yet.": "暂无请求日志。",
  "Failed to load logs": "加载日志失败",
  "First token / Total": "首包 / 总耗时", "Request ID": "请求 ID", "Unknown": "未知",
  "success": "成功", "error": "失败",
  "Tokens": "Token", "Total": "合计",
  "Token breakdown": "Token 明细", "Cost breakdown": "费用明细", "Model details": "模型详情",
  "Input price": "输入单价", "Output price": "输出单价", "Image price": "图像单价",
  "Markup": "加价倍率", "Provider cost": "服务商成本", "Charged": "实收",
  "Upstream model": "上游模型",
}

function initialLanguage(): Language {
  const stored = localStorage.getItem(STORAGE_KEY)
  if (stored === "en" || stored === "zh-CN") return stored
  return navigator.language.toLowerCase().startsWith("zh") ? "zh-CN" : "en"
}

type I18nValue = {
  language: Language
  setLanguage: (language: Language) => void
  t: (key: string, values?: Record<string, string | number>) => string
}

const I18nContext = createContext<I18nValue>({ language: "en", setLanguage: () => {}, t: (key) => key })

export function I18nProvider({ children }: { children: ReactNode }) {
  const [language, setLanguageState] = useState<Language>(initialLanguage)
  useEffect(() => { document.documentElement.lang = language }, [language])
  const setLanguage = useCallback((next: Language) => {
    localStorage.setItem(STORAGE_KEY, next)
    setLanguageState(next)
  }, [])
  const value = useMemo<I18nValue>(() => ({
    language,
    setLanguage,
    t: (key, values) => {
      let result = language === "zh-CN" ? (zhCN[key] ?? key) : key
      for (const [name, value] of Object.entries(values ?? {})) result = result.replaceAll(`{${name}}`, String(value))
      return result
    },
  }), [language, setLanguage])
  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>
}

// eslint-disable-next-line react-refresh/only-export-components
export function useI18n() { return useContext(I18nContext) }
