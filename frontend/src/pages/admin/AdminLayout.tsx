import type { ReactNode } from 'react'
import {
  ArrowLeft,
  Bell,
  CalendarClock,
  Cpu,
  Database,
  LogOut,
  Moon,
  Server,
  Shield,
  SlidersHorizontal,
  Sun,
} from 'lucide-react'
import { BrandLogo, cn } from '../../components/ui'
import type { AdminTab, GeoDBStatus, ThemeMode } from '../../types/api'

interface AdminLayoutProps {
  siteName: string
  version?: string
  adminUser: string
  activeTab: AdminTab
  onSelectTab: (tab: AdminTab) => void
  monitoringEnabled: boolean
  serverCount: number
  nodeCount: number
  onlineNodeCount: number
  geoStatus: GeoDBStatus
  theme: ThemeMode
  onToggleTheme: () => void
  onBackToDashboard: () => void
  onLogout: () => void
  children: ReactNode
}

export function AdminLayout({
  siteName,
  version,
  adminUser,
  activeTab,
  onSelectTab,
  monitoringEnabled,
  serverCount,
  nodeCount,
  onlineNodeCount,
  geoStatus,
  theme,
  onToggleTheme,
  onBackToDashboard,
  onLogout,
  children,
}: AdminLayoutProps) {
  const qqwryLoaded = Boolean(geoStatus.qqwryLoaded)
  const geoAllReady = geoStatus.countryLoaded && geoStatus.asnLoaded && qqwryLoaded
  const geoReady = geoStatus.countryLoaded && geoStatus.asnLoaded
  const geoPartial = geoStatus.countryLoaded || geoStatus.asnLoaded || qqwryLoaded
  const trimmedVersion = (version ?? '').trim()
  const versionLabel = trimmedVersion
    ? trimmedVersion.startsWith('v')
      ? trimmedVersion
      : `v${trimmedVersion}`
    : ''

  const navItems: Array<{
    id: AdminTab
    label: string
    icon: typeof Server
    badge?: string
    tone?: 'default' | 'emerald' | 'amber' | 'accent'
  }> = [
    {
      id: 'control',
      label: '运行总控',
      icon: SlidersHorizontal,
      badge: monitoringEnabled ? '运行中' : '已暂停',
      tone: monitoringEnabled ? 'emerald' : 'amber',
    },
    {
      id: 'servers',
      label: '服务器管理',
      icon: Server,
      badge: String(serverCount),
      tone: serverCount > 0 ? 'accent' : 'default',
    },
    {
      id: 'nodes',
      label: '探针与 Agent',
      icon: Cpu,
      badge: `${onlineNodeCount}/${nodeCount}`,
      tone: onlineNodeCount > 0 ? 'emerald' : 'default',
    },
    {
      id: 'alerts',
      label: '告警中心',
      icon: Bell,
    },
    {
      id: 'window-reports',
      label: '时段报告',
      icon: CalendarClock,
    },
    {
      id: 'system',
      label: '安全与 GeoIP',
      icon: Shield,
      badge: !geoReady ? 'Geo' : undefined,
      tone: !geoReady ? 'amber' : 'default',
    },
  ]

  const badgeToneClass = {
    default: 'bg-zinc-200/75 text-zinc-600 dark:bg-white/[0.07] dark:text-zinc-300',
    accent: 'bg-blue-500/12 text-blue-700 dark:bg-blue-500/18 dark:text-blue-300',
    emerald:
      'bg-emerald-500/12 text-emerald-700 dark:bg-emerald-500/18 dark:text-emerald-300',
    amber: 'bg-amber-500/14 text-amber-700 dark:bg-amber-500/18 dark:text-amber-300',
  }

  return (
    <div className="flex h-full w-full overflow-hidden bg-[#FBFBFD] dark:bg-[#09090B]">
      {/* Classic 228px Left Sidebar matching ClashTest */}
      <aside className="flex h-full w-[228px] shrink-0 select-none flex-col border-r border-zinc-200/85 bg-[#F6F6F8]/95 dark:border-white/[0.07] dark:bg-[#0C0C0F]">
        {/* Brand Header */}
        <div className="flex items-center gap-2.5 px-3.5 pb-3 pt-4">
          <BrandLogo className="h-8 w-8" />
          <div className="min-w-0 flex-1">
            <div className="flex items-center gap-1.5">
              <h1 className="truncate text-[14px] font-semibold tracking-[-0.02em] text-zinc-950 dark:text-zinc-50">
                {siteName || 'OwnCore.Ping'}
              </h1>
              {versionLabel && (
                <span
                  title={`当前版本 ${versionLabel}`}
                  className="num-tabular shrink-0 rounded-md border border-zinc-200/90 bg-zinc-100/85 px-1.5 py-0.5 font-mono-code text-[9.5px] font-medium leading-none text-zinc-500 dark:border-white/[0.08] dark:bg-white/[0.05] dark:text-zinc-400"
                >
                  {versionLabel}
                </span>
              )}
            </div>
            <p className="mt-0.5 truncate text-[10.5px] text-zinc-500 dark:text-zinc-400">
              管理控制台 · {adminUser || 'admin'}
            </p>
          </div>
        </div>

        {/* Back to Public Monitor Button */}
        <div className="px-2.5 pb-2.5">
          <button
            type="button"
            onClick={onBackToDashboard}
            className="flex w-full cursor-pointer items-center gap-2 rounded-xl border border-zinc-200/90 bg-white px-2.5 py-1.5 text-[12px] font-medium text-zinc-700 shadow-[0_1px_2px_rgba(15,23,42,0.03)] transition hover:border-zinc-300 hover:bg-zinc-50 hover:text-zinc-950 active:scale-[0.99] dark:border-white/[0.08] dark:bg-[#141418] dark:text-zinc-300 dark:hover:border-white/[0.15] dark:hover:text-white"
          >
            <ArrowLeft className="h-3.5 w-3.5 shrink-0" strokeWidth={1.75} />
            <span className="truncate">返回前台监控大屏</span>
          </button>
        </div>

        {/* 6 Admin Module Links */}
        <nav className="flex flex-1 flex-col gap-0.5 overflow-y-auto px-2.5 py-1">
          <div className="mx-1.5 mb-1.5 flex items-center gap-2">
            <div className="h-px flex-1 bg-zinc-200/80 dark:bg-white/[0.06]" />
            <span className="text-[10px] font-medium tracking-wider text-zinc-400 dark:text-zinc-500">
              平台管理
            </span>
            <div className="h-px flex-1 bg-zinc-200/80 dark:bg-white/[0.06]" />
          </div>

          {navItems.map((item) => {
            const Icon = item.icon
            const active = activeTab === item.id
            return (
              <button
                key={item.id}
                type="button"
                onClick={() => onSelectTab(item.id)}
                className={cn(
                  'group relative flex w-full cursor-pointer items-center gap-2.5 rounded-xl px-2.5 py-2 text-left text-[12.5px] transition-all duration-150',
                  active
                    ? 'bg-zinc-900/[0.06] font-semibold text-zinc-950 dark:bg-white/[0.08] dark:text-zinc-50'
                    : 'font-medium text-zinc-600 hover:bg-zinc-900/[0.04] hover:text-zinc-900 dark:text-zinc-400 dark:hover:bg-white/[0.04] dark:hover:text-zinc-100',
                )}
              >
                {active && (
                  <span className="absolute left-0 top-1/2 h-4 w-[3px] -translate-y-1/2 rounded-r-full bg-blue-600 dark:bg-blue-400" />
                )}
                <Icon
                  strokeWidth={active ? 2 : 1.65}
                  className={cn(
                    'h-4 w-4 shrink-0 transition-colors',
                    active
                      ? 'text-blue-600 dark:text-blue-400'
                      : 'text-zinc-400 group-hover:text-zinc-600 dark:text-zinc-500 dark:group-hover:text-zinc-300',
                  )}
                />
                <span className="flex-1 truncate">{item.label}</span>
                {item.badge && (
                  <span
                    className={cn(
                      'num-tabular shrink-0 rounded-md px-1.5 py-[2px] text-[10.5px] font-medium leading-none',
                      badgeToneClass[item.tone ?? 'default'],
                    )}
                  >
                    {item.badge}
                  </span>
                )}
              </button>
            )
          })}
        </nav>

        {/* Bottom GeoDB Status Pill + Theme + Logout */}
        <div className="flex flex-col gap-2 border-t border-zinc-200/80 p-2.5 dark:border-white/[0.07]">
          <button
            type="button"
            onClick={() => onSelectTab('system')}
            title={geoStatus.message || '管理离线 GeoIP2 / ASN 与纯真国内 IP 库'}
            className="flex w-full cursor-pointer items-center gap-2.5 rounded-xl border border-zinc-200/90 bg-white px-2.5 py-2 text-left transition hover:border-zinc-300 hover:bg-zinc-50 dark:border-white/[0.08] dark:bg-[#141418] dark:hover:border-white/[0.15]"
          >
            <Database
              strokeWidth={1.75}
              className={cn(
                'h-3.5 w-3.5 shrink-0',
                geoReady
                  ? 'text-emerald-500'
                  : geoPartial
                    ? 'text-blue-500'
                    : 'text-amber-500',
              )}
            />
            <div className="min-w-0 flex-1">
              <div className="flex items-center gap-1.5">
                <span
                  className={cn(
                    'h-1.5 w-1.5 shrink-0 rounded-full',
                    geoReady
                      ? 'bg-emerald-500'
                      : geoPartial
                        ? 'bg-blue-500'
                        : 'bg-amber-500',
                  )}
                />
                <span className="truncate text-[11px] font-medium text-zinc-800 dark:text-zinc-200">
                  {geoAllReady
                    ? 'GeoDB 完整就绪'
                    : geoReady
                      ? 'GeoDB 就绪'
                      : geoPartial
                        ? 'GeoDB 部分就绪'
                        : 'GeoDB 降级模式'}
                </span>
              </div>
              <div className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[10px] text-zinc-500 dark:text-zinc-400">
                <span className="inline-flex items-center gap-1 whitespace-nowrap">
                  <span
                    className={cn(
                      'h-1.5 w-1.5 rounded-full',
                      geoStatus.countryLoaded
                        ? 'bg-emerald-500'
                        : 'bg-zinc-300 dark:bg-zinc-700',
                    )}
                  />
                  Country
                </span>
                <span className="inline-flex items-center gap-1 whitespace-nowrap">
                  <span
                    className={cn(
                      'h-1.5 w-1.5 rounded-full',
                      geoStatus.asnLoaded
                        ? 'bg-emerald-500'
                        : 'bg-zinc-300 dark:bg-zinc-700',
                    )}
                  />
                  ASN
                </span>
                <span className="inline-flex items-center gap-1 whitespace-nowrap">
                  <span
                    className={cn(
                      'h-1.5 w-1.5 rounded-full',
                      qqwryLoaded
                        ? 'bg-emerald-500'
                        : 'bg-zinc-300 dark:bg-zinc-700',
                    )}
                  />
                  纯真IP
                </span>
              </div>
            </div>
          </button>

          <div className="grid grid-cols-2 gap-1.5">
            <button
              type="button"
              onClick={onToggleTheme}
              className="flex cursor-pointer items-center justify-center gap-1.5 rounded-lg border border-zinc-200/90 bg-white px-2 py-1.5 text-[11.5px] font-medium text-zinc-600 transition hover:bg-zinc-50 hover:text-zinc-900 dark:border-white/[0.08] dark:bg-[#141418] dark:text-zinc-300 dark:hover:bg-[#1A1A20]"
            >
              {theme === 'dark' ? (
                <>
                  <Sun className="h-3.5 w-3.5 text-amber-400" />
                  <span>浅色</span>
                </>
              ) : (
                <>
                  <Moon className="h-3.5 w-3.5" />
                  <span>深色</span>
                </>
              )}
            </button>
            <button
              type="button"
              onClick={onLogout}
              className="flex cursor-pointer items-center justify-center gap-1.5 rounded-lg border border-zinc-200/90 bg-white px-2 py-1.5 text-[11.5px] font-medium text-zinc-600 transition hover:border-rose-500/30 hover:bg-rose-500/10 hover:text-rose-700 dark:border-white/[0.08] dark:bg-[#141418] dark:text-zinc-300 dark:hover:text-rose-300"
            >
              <LogOut className="h-3.5 w-3.5" />
              <span>退出</span>
            </button>
          </div>
        </div>
      </aside>

      {/* Main Scrollable Admin Content */}
      <main className="min-h-0 flex-1 overflow-y-auto px-6 py-5">
        <div className="mx-auto max-w-[1220px]">{children}</div>
      </main>
    </div>
  )
}
