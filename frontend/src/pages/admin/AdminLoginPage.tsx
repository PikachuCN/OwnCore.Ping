import { useState, type FormEvent } from 'react'
import { ArrowLeft, Lock, Moon, Shield, Sun } from 'lucide-react'
import { api } from '../../api/client'
import { SiteFooter } from '../../components/SiteFooter'
import { BrandLogo, Button, FieldInput, SurfaceCard } from '../../components/ui'
import type { ThemeMode } from '../../types/api'
import { extractErrorMessage } from '../../utils/format'

interface AdminLoginPageProps {
  siteName: string
  requireLogin: boolean
  theme: ThemeMode
  onToggleTheme: () => void
  onSuccess: (username: string) => void
  onBackToDashboard?: () => void
  icpEnabled?: boolean
  icpNumber?: string
  icpUrl?: string
  publicSecurityNumber?: string
}

export function AdminLoginPage({
  siteName,
  requireLogin,
  theme,
  onToggleTheme,
  onSuccess,
  onBackToDashboard,
  icpEnabled,
  icpNumber,
  icpUrl,
  publicSecurityNumber,
}: AdminLoginPageProps) {
  const [username, setUsername] = useState('admin')
  const [password, setPassword] = useState('')
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault()
    if (!username.trim() || !password) {
      setError('请输入管理员用户名与密码')
      return
    }
    setLoading(true)
    setError('')
    try {
      const res = await api.login(username.trim(), password)
      onSuccess(res.username)
    } catch (err) {
      setError(extractErrorMessage(err))
    } finally {
      setLoading(false)
    }
  }

  return (
    <div className="relative flex h-full w-full flex-col bg-transparent">
      {/* Subtle top-right theme toggle */}
      <div className="fixed right-4 top-4 z-20 flex items-center gap-2">
        {!requireLogin && onBackToDashboard && (
          <Button variant="secondary" size="xs" onClick={onBackToDashboard}>
            <ArrowLeft className="h-3.5 w-3.5" />
            <span>返回公开监控台</span>
          </Button>
        )}
        <button
          type="button"
          onClick={onToggleTheme}
          title={theme === 'dark' ? '切换浅色模式' : '切换深色模式'}
          className="liquid-glass-inset flex h-8 w-8 cursor-pointer items-center justify-center rounded-lg border text-zinc-600 transition hover:text-zinc-950 dark:text-zinc-300 dark:hover:text-white"
        >
          {theme === 'dark' ? (
            <Sun className="h-3.5 w-3.5 text-amber-400" />
          ) : (
            <Moon className="h-3.5 w-3.5" />
          )}
        </button>
      </div>

      <div className="flex min-h-0 flex-1 items-center justify-center overflow-y-auto px-4 py-12">
        <SurfaceCard padding="lg" className="modal-enter w-full max-w-[380px]">
          <div className="flex flex-col items-center text-center">
            <BrandLogo className="h-10 w-10" />
            <h1 className="mt-3 text-[18px] font-semibold tracking-[-0.02em] text-zinc-950 dark:text-zinc-50">
              {siteName || 'OwnCore.Ping'}
            </h1>
            <p className="mt-1 text-[12px] text-zinc-500 dark:text-zinc-400">
              {requireLogin
                ? '当前站点已启用全站访问保护，请使用管理员账号登录'
                : '登录管理后台以配置监控目标、分布式探针与告警通知'}
            </p>
          </div>

          <form onSubmit={handleSubmit} className="mt-5 space-y-3.5">
            <FieldInput
              label="管理员账号"
              inputSize="md"
              autoComplete="username"
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              placeholder="admin"
            />

            <FieldInput
              label="密码"
              type="password"
              inputSize="md"
              autoComplete="current-password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder="请输入管理员密码"
            />

            {error && (
              <div className="rounded-xl border border-rose-500/25 bg-rose-500/10 px-3 py-2 text-[12px] text-rose-700 dark:border-rose-400/25 dark:text-rose-300">
                {error}
              </div>
            )}

            <Button
              type="submit"
              variant="accent"
              size="md"
              loading={loading}
              className="w-full"
            >
              {!loading && <Lock className="h-3.5 w-3.5" />}
              <span>登录管理后台</span>
            </Button>
          </form>

          <div className="mt-4 flex items-center justify-center gap-1.5 border-t border-zinc-200/75 pt-3 text-[11px] text-zinc-400 dark:border-white/[0.07] dark:text-zinc-500">
            <Shield className="h-3 w-3" />
            <span>首次启动密码可在主控服务启动日志中查看</span>
          </div>
        </SurfaceCard>
      </div>

      <SiteFooter
        enabled={icpEnabled}
        icpNumber={icpNumber}
        icpUrl={icpUrl}
        publicSecurityNumber={publicSecurityNumber}
      />
    </div>
  )
}
