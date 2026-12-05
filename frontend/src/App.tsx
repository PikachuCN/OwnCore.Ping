import { useCallback, useEffect, useRef, useState } from 'react'
import { Cpu, FileBarChart2, Globe2, Radio } from 'lucide-react'
import {
  ApiError,
  api,
  isDemoMode,
  setClientPrivacyTransport,
  subscribeLiveStream,
} from './api/client'
import { CommandPalette } from './components/CommandPalette'
import { SiteFooter } from './components/SiteFooter'
import { ToastContainer } from './components/ToastContainer'
import { TopNavBar } from './components/TopNavBar'
import { SegmentedControl } from './components/ui'
import { WallpaperBackdrop } from './components/WallpaperBackdrop'
import { AdminAlertsPage } from './pages/admin/AdminAlertsPage'
import { AdminAppearancePage } from './pages/admin/AdminAppearancePage'
import { AdminControlPage } from './pages/admin/AdminControlPage'
import { AdminLayout } from './pages/admin/AdminLayout'
import { AdminLoginPage } from './pages/admin/AdminLoginPage'
import { AdminNodesPage } from './pages/admin/AdminNodesPage'
import { AdminServersPage } from './pages/admin/AdminServersPage'
import { AdminSystemPage } from './pages/admin/AdminSystemPage'
import { AdminWindowReportsPage } from './pages/admin/AdminWindowReportsPage'
import { AgentsView } from './pages/dashboard/AgentsView'
import { MonitorView } from './pages/dashboard/MonitorView'
import { StabilityReportView } from './pages/dashboard/StabilityReportView'
import { TopologyView } from './pages/dashboard/TopologyView'
import type {
  AdminTab,
  AggregatedServerView,
  BootstrapResponse,
  DashboardTab,
  GeoDBStatus,
  HostMetric,
  MonitorNode,
  ResolvedAppearanceState,
  SystemSettings,
  ThemeMode,
  ToastItem,
} from './types/api'
import {
  createInitialAppearanceState,
  normalizeAppearanceState,
  useAppearanceEffect,
} from './utils/appearance'
import { extractErrorMessage } from './utils/format'
import { PrivacyProvider } from './utils/privacy'

interface RouteState {
  area: 'dashboard' | 'admin'
  dashboardTab: DashboardTab
  adminTab: AdminTab
}

function parsePathname(pathname: string): RouteState {
  const clean = pathname.replace(/\/+$/, '') || '/'
  if (clean === '/admin' || clean.startsWith('/admin/')) {
    const seg = clean.slice('/admin'.length).replace(/^\//, '')
    const validAdmin: AdminTab[] = [
      'control',
      'servers',
      'nodes',
      'alerts',
      'window-reports',
      'appearance',
      'system',
    ]
    const adminTab = validAdmin.includes(seg as AdminTab)
      ? (seg as AdminTab)
      : 'control'
    return { area: 'admin', dashboardTab: 'topology', adminTab }
  }
  const seg = clean.replace(/^\//, '')
  const validDash: DashboardTab[] = ['topology', 'monitor', 'agents', 'report']
  const dashboardTab = validDash.includes(seg as DashboardTab)
    ? (seg as DashboardTab)
    : 'topology'
  return { area: 'dashboard', dashboardTab, adminTab: 'control' }
}

function buildPath(state: RouteState): string {
  const suffix =
    typeof window !== 'undefined' && window.location.search
      ? window.location.search
      : ''
  if (state.area === 'admin') {
    return `/admin/${state.adminTab}${suffix}`
  }
  return state.dashboardTab === 'topology'
    ? `/${suffix}`
    : `/${state.dashboardTab}${suffix}`
}

const DEFAULT_GEO: GeoDBStatus = {
  geoDir: './data/geo',
  countryLoaded: false,
  countrySize: 0,
  asnLoaded: false,
  asnSize: 0,
  usingFallback: true,
}

export function App() {
  const [route, setRoute] = useState<RouteState>(() =>
    parsePathname(typeof window !== 'undefined' ? window.location.pathname : '/'),
  )
  const [theme, setTheme] = useState<ThemeMode>(() => {
    if (typeof window === 'undefined') return 'dark'
    const stored = window.localStorage.getItem('owncore-ping-theme')
    return stored === 'light' ? 'light' : 'dark'
  })
  const [privacyMode, setPrivacyMode] = useState<boolean>(() => {
    if (typeof window === 'undefined') return false
    const enabled = window.localStorage.getItem('owncore-ping-privacy') === '1'
    setClientPrivacyTransport(enabled)
    return enabled
  })

  const [bootstrap, setBootstrap] = useState<BootstrapResponse | null>(null)
  const [bootLoading, setBootLoading] = useState(true)
  const [appearanceState, setAppearanceState] = useState<ResolvedAppearanceState>(
    () => createInitialAppearanceState('default', 'solid'),
  )
  const [activeProbeId, setActiveProbeId] = useState<string>('all')
  const [servers, setServers] = useState<AggregatedServerView[]>([])
  const [agents, setAgents] = useState<MonitorNode[]>([])
  const [sseConnected, setSseConnected] = useState(false)
  const [refreshNonce, setRefreshNonce] = useState(0)

  const effectiveBackdrop = useAppearanceEffect(appearanceState, theme)

  const handleAppearanceChange = useCallback(
    (incoming: ResolvedAppearanceState) => {
      const normalized = normalizeAppearanceState(incoming)
      setAppearanceState((prev) => ({
        ...normalized,
        // Preserve admin-only local path metadata if an intermediate SSE broadcast stripped it
        skinsDir: normalized.skinsDir || prev.skinsDir,
        wallpapersDir: normalized.wallpapersDir || prev.wallpapersDir,
      }))
    },
    [],
  )

  const [paletteOpen, setPaletteOpen] = useState(false)
  const [extServerId, setExtServerId] = useState<string | null>(null)
  const [extAgentId, setExtAgentId] = useState<string | null>(null)
  const [toasts, setToasts] = useState<ToastItem[]>([])

  const notify = useCallback(
    (
      type: 'info' | 'success' | 'warning' | 'error',
      title: string,
      detail?: string,
    ) => {
      const id = `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`
      setToasts((prev) => [...prev.slice(-3), { id, type, title, detail }])
      window.setTimeout(() => {
        setToasts((prev) => prev.filter((t) => t.id !== id))
      }, 4200)
    },
    [],
  )

  const dismissToast = useCallback((id: string) => {
    setToasts((prev) => prev.filter((t) => t.id !== id))
  }, [])

  const navigate = useCallback((next: RouteState) => {
    setRoute(next)
    if (typeof window !== 'undefined') {
      const target = buildPath(next)
      if (window.location.pathname + window.location.search !== target) {
        window.history.pushState(null, '', target)
      }
    }
  }, [])

  useEffect(() => {
    const onPop = () => setRoute(parsePathname(window.location.pathname))
    window.addEventListener('popstate', onPop)
    return () => window.removeEventListener('popstate', onPop)
  }, [])

  useEffect(() => {
    const root = document.documentElement
    if (theme === 'dark') root.classList.add('dark')
    else root.classList.remove('dark')
    window.localStorage.setItem('owncore-ping-theme', theme)
  }, [theme])

  const handleChangePrivacy = useCallback((next: boolean) => {
    setClientPrivacyTransport(next)
    setPrivacyMode(next)
    window.localStorage.setItem('owncore-ping-privacy', next ? '1' : '0')
    setRefreshNonce((n) => n + 1)
  }, [])

  // Ctrl+K / Cmd+K global shortcut
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        setPaletteOpen((v) => !v)
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [])

  const loadBootstrap = useCallback(async () => {
    try {
      const b = await api.getBootstrap()
      setBootstrap(b)
      if (b.appearance) {
        setAppearanceState(normalizeAppearanceState(b.appearance))
      }
      if (b.siteName) {
        document.title = `${b.siteName} — 分布式服务器与路由拓扑监测平台`
      }
      return b
    } catch (err) {
      notify('error', '初始化站点配置失败', extractErrorMessage(err))
      return null
    } finally {
      setBootLoading(false)
    }
  }, [notify])

  const loadDashboardData = useCallback(
    async (probeId: string, locked: boolean) => {
      if (locked) return
      try {
        const [ov, ag] = await Promise.all([
          api.getDashboardOverview(probeId),
          api.getAgents(),
        ])
        setServers(ov.servers ?? [])
        setAgents(ag.agents ?? [])
        setBootstrap((prev) =>
          prev
            ? {
                ...prev,
                monitoringEnabled: ov.monitoringEnabled,
                probes: ov.probes ?? prev.probes,
                agentCount: ag.total,
                onlineAgentCount: ag.online,
              }
            : prev,
        )
      } catch (err) {
        if (err instanceof ApiError && err.status === 401) {
          setBootstrap((prev) =>
            prev ? { ...prev, authenticated: false, requireLogin: true } : prev,
          )
          return
        }
        notify('error', '刷新监控数据失败', extractErrorMessage(err))
      }
    },
    [notify],
  )

  useEffect(() => {
    void loadBootstrap()
  }, [loadBootstrap])

  const isLockedPublic =
    Boolean(bootstrap?.requireLogin) && !Boolean(bootstrap?.authenticated)
  const effectiveTransportPrivacy =
    privacyMode || (!Boolean(bootstrap?.authenticated) && Boolean(bootstrap?.guestPrivacyMode))

  useEffect(() => {
    if (!bootstrap || isLockedPublic) return
    void loadDashboardData(activeProbeId, false)
  }, [
    bootstrap?.authenticated,
    activeProbeId,
    isLockedPublic,
    effectiveTransportPrivacy,
    loadDashboardData,
  ])

  // Graceful live SSE subscription with throttled overview refresh
  const pendingRefreshRef = useRef<number | null>(null)
  useEffect(() => {
    if (!bootstrap || isLockedPublic) return
    const scheduleRefresh = () => {
      if (pendingRefreshRef.current !== null) return
      pendingRefreshRef.current = window.setTimeout(() => {
        pendingRefreshRef.current = null
        void loadDashboardData(activeProbeId, false)
        setRefreshNonce((n) => n + 1)
      }, 900)
    }

    const unsub = subscribeLiveStream(
      (ev) => {
        if (ev.type === 'host_metric' && ev.data && typeof ev.data === 'object') {
          const payload = ev.data as { nodeId?: string; metric?: HostMetric }
          if (payload.nodeId && payload.metric) {
            setAgents((prev) =>
              prev.map((a) =>
                a.id === payload.nodeId
                  ? {
                      ...a,
                      status: 'online',
                      latestHostMetric: payload.metric,
                      lastSeenAt: new Date().toISOString(),
                    }
                  : a,
              ),
            )
            return
          }
        }
        if (ev.type === 'appearance_update' && ev.data && typeof ev.data === 'object') {
          handleAppearanceChange(ev.data as ResolvedAppearanceState)
          return
        }
        if (ev.type === 'settings_update' && ev.data && typeof ev.data === 'object') {
          const s = ev.data as Partial<BootstrapResponse>
          setBootstrap((prev) => {
            if (!prev) return prev
            const next = { ...prev, ...s }
            return {
              ...next,
              privacyEnforced: !next.authenticated && Boolean(next.guestPrivacyMode),
            }
          })
          scheduleRefresh()
          return
        }
        if (
          ev.type === 'probe_update' ||
          ev.type === 'node_status' ||
          ev.type === 'alert_event'
        ) {
          scheduleRefresh()
        }
      },
      setSseConnected,
      effectiveTransportPrivacy,
    )

    return () => {
      unsub()
      if (pendingRefreshRef.current !== null) {
        window.clearTimeout(pendingRefreshRef.current)
        pendingRefreshRef.current = null
      }
    }
  }, [
    bootstrap !== null,
    isLockedPublic,
    activeProbeId,
    effectiveTransportPrivacy,
    loadDashboardData,
    handleAppearanceChange,
  ])

  const handleLoginSuccess = async (username: string) => {
    notify('success', `欢迎回来，${username}`)
    const b = await loadBootstrap()
    if (b) {
      void loadDashboardData(activeProbeId, false)
    }
  }

  const handleLogout = async () => {
    try {
      await api.logout()
    } catch {
      // ignore logout network error
    }
    setServers([])
    setAgents([])
    setExtServerId(null)
    setExtAgentId(null)
    notify('info', '已退出管理员登录')
    await loadBootstrap()
    navigate({ area: 'dashboard', dashboardTab: 'topology', adminTab: 'control' })
  }

  const handleAdminSettingsChanged = (s: SystemSettings) => {
    if (s.siteName) {
      document.title = `${s.siteName} — 分布式服务器与路由拓扑监测平台`
    }
    setBootstrap((prev) =>
      prev
        ? {
            ...prev,
            siteName: s.siteName,
            monitoringEnabled: s.monitoringEnabled,
            centerProbeEnabled: s.centerProbeEnabled,
            probeIntervalSec: s.probeIntervalSec,
            samplesPerRound: s.samplesPerRound,
            timeoutSec: s.timeoutSec,
            routeCheckEvery: s.routeCheckEvery,
            requireLogin: s.requireLogin,
            guestPrivacyMode: s.guestPrivacyMode,
            privacyEnforced: !prev.authenticated && Boolean(s.guestPrivacyMode),
            icpEnabled: Boolean(s.icpEnabled),
            icpNumber: s.icpEnabled ? s.icpNumber : '',
            icpUrl: s.icpEnabled ? s.icpUrl : '',
            publicSecurityNumber: s.icpEnabled ? s.publicSecurityNumber : '',
          }
        : prev,
    )
    void loadDashboardData(activeProbeId, false)
  }

  const toggleTheme = () => setTheme((t) => (t === 'dark' ? 'light' : 'dark'))

  const siteName = bootstrap?.siteName || 'OwnCore.Ping'
  const authenticated = Boolean(bootstrap?.authenticated)
  const requireLogin = Boolean(bootstrap?.requireLogin)
  const privacyEnforced = !authenticated && Boolean(bootstrap?.guestPrivacyMode)
  const probes = bootstrap?.probes ?? []
  const onlineServers = servers.filter((s) => s.reachable).length
  const onlineAgents = agents.filter((a) => a.status === 'online').length

  const renderContent = () => {
    if (bootLoading) {
      return (
        <div className="flex h-full w-full items-center justify-center bg-transparent text-xs text-zinc-400">
          正在连接 OwnCore.Ping 服务...
        </div>
      )
    }

    // Gate 1: Full-site requireLogin OR /admin route when unauthenticated
    if (isLockedPublic || (route.area === 'admin' && !authenticated)) {
      return (
        <>
          <AdminLoginPage
            siteName={siteName}
            requireLogin={requireLogin}
            theme={theme}
            onToggleTheme={toggleTheme}
            onSuccess={(user) => void handleLoginSuccess(user)}
            icpEnabled={bootstrap?.icpEnabled}
            icpNumber={bootstrap?.icpNumber}
            icpUrl={bootstrap?.icpUrl}
            publicSecurityNumber={bootstrap?.publicSecurityNumber}
            onBackToDashboard={
              !requireLogin
                ? () =>
                    navigate({
                      area: 'dashboard',
                      dashboardTab: 'topology',
                      adminTab: 'control',
                    })
                : undefined
            }
          />
          <ToastContainer toasts={toasts} onDismiss={dismissToast} />
        </>
      )
    }

    // Gate 2: Protected Admin Panel with Classic 228px Left Sidebar
    if (route.area === 'admin') {
      const totalNodes = new Set([...probes.map((p) => p.id), ...agents.map((a) => a.id)]).size
      const onlineNodes = new Set([
        ...probes.filter((p) => p.status === 'online').map((p) => p.id),
        ...agents.filter((a) => a.status === 'online').map((a) => a.id),
      ]).size

      return (
        <PrivacyProvider
          privacyMode={false}
          enforced={false}
          onChangePrivacyMode={handleChangePrivacy}
        >
          <AdminLayout
            siteName={siteName}
            version={bootstrap?.version}
            adminUser={bootstrap?.adminUser || 'admin'}
            activeTab={route.adminTab}
            onSelectTab={(tab) =>
              navigate({ area: 'admin', dashboardTab: route.dashboardTab, adminTab: tab })
            }
            monitoringEnabled={Boolean(bootstrap?.monitoringEnabled)}
            serverCount={servers.length}
            nodeCount={totalNodes}
            onlineNodeCount={onlineNodes}
            geoStatus={bootstrap?.geoStatus ?? DEFAULT_GEO}
            theme={theme}
            onToggleTheme={toggleTheme}
            onBackToDashboard={() => {
              void loadDashboardData(activeProbeId, false)
              navigate({
                area: 'dashboard',
                dashboardTab: route.dashboardTab,
                adminTab: route.adminTab,
              })
            }}
            onLogout={() => void handleLogout()}
          >
            {route.adminTab === 'control' && (
              <AdminControlPage
                onSettingsChanged={handleAdminSettingsChanged}
                onReloginRequired={() => {
                  void loadBootstrap()
                }}
                onNotify={notify}
              />
            )}
            {route.adminTab === 'servers' && (
              <AdminServersPage
                onMutated={() => void loadDashboardData(activeProbeId, false)}
                onNotify={notify}
              />
            )}
            {route.adminTab === 'nodes' && (
              <AdminNodesPage
                onMutated={() => {
                  void loadBootstrap()
                  void loadDashboardData(activeProbeId, false)
                }}
                onNotify={notify}
              />
            )}
            {route.adminTab === 'alerts' && <AdminAlertsPage onNotify={notify} />}
            {route.adminTab === 'window-reports' && (
              <AdminWindowReportsPage onNotify={notify} />
            )}
            {route.adminTab === 'appearance' && (
              <AdminAppearancePage
                appearanceState={appearanceState}
                theme={theme}
                onToggleTheme={toggleTheme}
                onAppearanceChange={handleAppearanceChange}
                onNotify={notify}
              />
            )}
            {route.adminTab === 'system' && (
              <AdminSystemPage
                onSettingsChanged={handleAdminSettingsChanged}
                onGeoStatusChanged={(geoStatus) =>
                  setBootstrap((prev) => (prev ? { ...prev, geoStatus } : prev))
                }
                onNotify={notify}
              />
            )}
          </AdminLayout>
          <ToastContainer toasts={toasts} onDismiss={dismissToast} />
        </PrivacyProvider>
      )
    }

    // Gate 3: Public Full-Width Dashboard Shell (Single-Line TopNavBar, NO left sidebar!)
    return (
      <PrivacyProvider
        privacyMode={privacyMode}
        enforced={privacyEnforced}
        onChangePrivacyMode={handleChangePrivacy}
      >
        <div className="flex h-full w-full flex-col overflow-hidden bg-transparent text-zinc-900 dark:text-zinc-100">
          <TopNavBar
            siteName={siteName}
            version={bootstrap?.version}
            monitoringEnabled={Boolean(bootstrap?.monitoringEnabled)}
            sseConnected={sseConnected}
            isDemo={isDemoMode()}
            activeTab={route.dashboardTab}
            onSelectTab={(tab) =>
              navigate({ area: 'dashboard', dashboardTab: tab, adminTab: route.adminTab })
            }
            probes={probes}
            activeProbeId={activeProbeId}
            onSelectProbe={setActiveProbeId}
            serverCount={servers.length}
            onlineServerCount={onlineServers}
            agentCount={agents.length}
            onlineAgentCount={onlineAgents}
            theme={theme}
            onToggleTheme={toggleTheme}
            onOpenCommandPalette={() => setPaletteOpen(true)}
            onOpenAdmin={() =>
              navigate({ area: 'admin', dashboardTab: route.dashboardTab, adminTab: 'control' })
            }
            authenticated={authenticated}
          />

          {/* Mobile/Tablet Secondary Tab Strip */}
          <div className="liquid-glass-topbar relative z-20 flex shrink-0 items-center justify-center border-b px-3 py-1.5 lg:hidden">
            <SegmentedControl<DashboardTab>
              size="xs"
              fullWidth
              value={route.dashboardTab}
              onChange={(tab) =>
                navigate({ area: 'dashboard', dashboardTab: tab, adminTab: route.adminTab })
              }
              options={[
                { value: 'topology', label: '路由拓扑', icon: <Globe2 className="h-3 w-3" /> },
                { value: 'monitor', label: '实时监控', icon: <Radio className="h-3 w-3" /> },
                { value: 'agents', label: '主机探针', icon: <Cpu className="h-3 w-3" /> },
                { value: 'report', label: '稳定性汇报', icon: <FileBarChart2 className="h-3 w-3" /> },
              ]}
            />
          </div>

          {/* Full-Width Canvas */}
          <main className="flex min-h-0 flex-1 flex-col overflow-hidden p-3 sm:p-4">
            {route.dashboardTab === 'topology' && (
              <TopologyView
                servers={servers}
                probes={probes}
                activeProbeId={activeProbeId}
                theme={theme}
                authenticated={authenticated}
                externalSelectServerId={extServerId}
                onClearExternalSelect={() => setExtServerId(null)}
                onOpenAdminServers={() =>
                  navigate({
                    area: 'admin',
                    dashboardTab: route.dashboardTab,
                    adminTab: 'servers',
                  })
                }
                onNotify={notify}
              />
            )}

            {route.dashboardTab === 'monitor' && (
              <MonitorView
                probeId={activeProbeId}
                theme={theme}
                refreshNonce={refreshNonce}
                authenticated={authenticated}
                onOpenReport={() =>
                  navigate({
                    area: 'dashboard',
                    dashboardTab: 'report',
                    adminTab: route.adminTab,
                  })
                }
                onNotify={notify}
              />
            )}

            {route.dashboardTab === 'agents' && (
              <AgentsView
                agents={agents}
                theme={theme}
                externalSelectAgentId={extAgentId}
                onClearExternalSelect={() => setExtAgentId(null)}
                onOpenAdminNodes={() =>
                  navigate({
                    area: 'admin',
                    dashboardTab: route.dashboardTab,
                    adminTab: 'nodes',
                  })
                }
                onNotify={notify}
              />
            )}

            {route.dashboardTab === 'report' && (
              <StabilityReportView
                probeId={activeProbeId}
                theme={theme}
                authenticated={authenticated}
                onNotify={notify}
              />
            )}
          </main>

          <SiteFooter
            enabled={bootstrap?.icpEnabled}
            icpNumber={bootstrap?.icpNumber}
            icpUrl={bootstrap?.icpUrl}
            publicSecurityNumber={bootstrap?.publicSecurityNumber}
          />
        </div>

        <CommandPalette
          open={paletteOpen}
          onClose={() => setPaletteOpen(false)}
          servers={servers}
          probes={probes}
          agents={agents}
          theme={theme}
          onSelectTab={(tab) =>
            navigate({ area: 'dashboard', dashboardTab: tab, adminTab: route.adminTab })
          }
          onSelectProbe={setActiveProbeId}
          onSelectServer={(serverId) => {
            navigate({ area: 'dashboard', dashboardTab: 'topology', adminTab: route.adminTab })
            setExtServerId(serverId)
          }}
          onSelectAgent={(nodeId) => {
            navigate({ area: 'dashboard', dashboardTab: 'agents', adminTab: route.adminTab })
            setExtAgentId(nodeId)
          }}
          onOpenAdmin={() =>
            navigate({ area: 'admin', dashboardTab: route.dashboardTab, adminTab: 'control' })
          }
          onToggleTheme={toggleTheme}
        />

        <ToastContainer toasts={toasts} onDismiss={dismissToast} />
      </PrivacyProvider>
    )
  }

  return (
    <div className="liquid-glass-shell relative h-full w-full overflow-hidden text-zinc-900 dark:text-zinc-100">
      <WallpaperBackdrop
        backdrop={effectiveBackdrop}
        tuning={appearanceState.settings.glass}
        theme={theme}
      />
      <div className="relative z-10 flex h-full w-full flex-col overflow-hidden">
        {renderContent()}
      </div>
    </div>
  )
}

export default App
