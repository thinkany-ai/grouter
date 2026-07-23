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
  "Internal upstream models and cost prices. Public API names are managed exclusively on the Routes page.": "管理上游原子模型和成本价；公共模型名称统一在路由页面配置。",
  "The only public model namespace: selling prices, load balancing and fallback across internal models.": "管理公共模型名称、销售价、负载均衡和故障转移。",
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
