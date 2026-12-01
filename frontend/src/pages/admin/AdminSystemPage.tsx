import { useEffect, useRef, useState } from 'react'
import {
  Database,
  Download,
  KeyRound,
  RefreshCw,
  Save,
  Shield,
  Upload,
} from 'lucide-react'
import { api } from '../../api/client'
import {
  Badge,
  Button,
  FieldInput,
  PageHeader,
  SectionHeader,
  SettingRow,
  SurfaceCard,
  ToggleSwitch,
} from '../../components/ui'
import type { GeoDBStatus, SystemSettings } from '../../types/api'
import {
  extractErrorMessage,
  formatBytes,
  formatDateTime,
} from '../../utils/format'
import { usePrivacy } from '../../utils/privacy'

interface AdminSystemPageProps {
  onSettingsChanged: (settings: SystemSettings) => void
  onGeoStatusChanged: (status: GeoDBStatus) => void
  onNotify: (
    type: 'info' | 'success' | 'warning' | 'error',
    title: string,
    detail?: string,
  ) => void
}

export function AdminSystemPage({
  onSettingsChanged,
  onGeoStatusChanged,
  onNotify,
}: AdminSystemPageProps) {
  const { maskIP } = usePrivacy()
  const [settings, setSettings] = useState<SystemSettings | null>(null)
  const [geoStatus, setGeoStatus] = useState<GeoDBStatus | null>(null)
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)

  // Password form
  const [oldPassword, setOldPassword] = useState('')
  const [newPassword, setNewPassword] = useState('')
  const [confirmPassword, setConfirmPassword] = useState('')
  const [changingPwd, setChangingPwd] = useState(false)

  // GeoDB operations
  const [downloadingTarget, setDownloadingTarget] = useState<
    'all' | 'country' | 'asn' | 'qqwry' | null
  >(null)
  const [uploadingKind, setUploadingKind] = useState<
    'country' | 'asn' | 'qqwry' | null
  >(null)
  const [refreshingGeo, setRefreshingGeo] = useState(false)
  const countryFileRef = useRef<HTMLInputElement | null>(null)
  const asnFileRef = useRef<HTMLInputElement | null>(null)
  const qqwryFileRef = useRef<HTMLInputElement | null>(null)
  const downloadingGeo = downloadingTarget !== null

  useEffect(() => {
    let cancelled = false
    Promise.all([api.getAdminSettings(), api.getGeoStatus()])
      .then(([sRes, gRes]) => {
        if (!cancelled) {
          setSettings(sRes.settings)
          setGeoStatus(gRes)
        }
      })
      .catch((err) => {
        if (!cancelled) {
          onNotify('error', '加载系统安全配置失败', extractErrorMessage(err))
        }
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [onNotify])

  const handleSaveSettings = async () => {
    if (!settings) return
    setSaving(true)
    try {
      const res = await api.updateAdminSettings(settings)
      setSettings(res.settings)
      onSettingsChanged(res.settings)
      onNotify('success', '访问控制与站点设置已保存')
    } catch (err) {
      onNotify('error', '保存设置失败', extractErrorMessage(err))
    } finally {
      setSaving(false)
    }
  }

  const handleChangePassword = async () => {
    if (!oldPassword || !newPassword) {
      onNotify('warning', '请填写原密码与新密码')
      return
    }
    if (newPassword.length < 8) {
      onNotify('warning', '新密码长度至少为 8 位')
      return
    }
    if (newPassword !== confirmPassword) {
      onNotify('warning', '两次输入的新密码不一致')
      return
    }
    setChangingPwd(true)
    try {
      await api.changePassword(oldPassword, newPassword)
      setOldPassword('')
      setNewPassword('')
      setConfirmPassword('')
      onNotify('success', '管理员密码已修改')
    } catch (err) {
      onNotify('error', '修改密码失败', extractErrorMessage(err))
    } finally {
      setChangingPwd(false)
    }
  }

  const handleDownloadGeo = async (
    target: 'all' | 'country' | 'asn' | 'qqwry' = 'all',
  ) => {
    setDownloadingTarget(target)
    try {
      const status = await api.downloadGeoDBs(target)
      setGeoStatus(status)
      onGeoStatusChanged(status)
      const label =
        target === 'qqwry'
          ? '纯真国内 IP 库更新完成'
          : target === 'country'
            ? 'Country 地理库更新完成'
            : target === 'asn'
              ? 'ASN 运营商库更新完成'
              : '离线 GeoIP / ASN 与纯真国内 IP 库更新完成'
      onNotify('success', label, status.message)
    } catch (err) {
      onNotify('error', '在线下载离线 IP 库失败', extractErrorMessage(err))
    } finally {
      setDownloadingTarget(null)
    }
  }

  const handleForceRefreshGeo = async () => {
    setRefreshingGeo(true)
    try {
      const res = await api.forceRefreshGeoData(false)
      if (res.geoStatus) {
        setGeoStatus(res.geoStatus)
        onGeoStatusChanged(res.geoStatus)
      }
      onNotify(
        'success',
        `已重载 IP 库并回刷 ${res.updatedTraces} 条路由归属快照`,
        res.centerPublicIp
          ? `已刷新 ${res.updatedNodes} 个节点归属 · 主控外网 IP：${maskIP(res.centerPublicIp)}`
          : `已刷新 ${res.updatedNodes} 个节点归属`,
      )
    } catch (err) {
      onNotify('error', '强制刷新归属数据失败', extractErrorMessage(err))
    } finally {
      setRefreshingGeo(false)
    }
  }

  const handleUploadGeo = async (
    kind: 'country' | 'asn' | 'qqwry',
    file?: File | null,
  ) => {
    if (!file) return
    setUploadingKind(kind)
    try {
      const status = await api.uploadGeoDB(kind, file)
      setGeoStatus(status)
      onGeoStatusChanged(status)
      const label =
        kind === 'country'
          ? 'Country MMDB 数据库'
          : kind === 'asn'
            ? 'ASN MMDB 数据库'
            : '纯真国内 IP 库 (qqwry.dat)'
      onNotify('success', `已成功导入 ${label}`)
    } catch (err) {
      onNotify('error', '上传离线 IP 数据库文件失败', extractErrorMessage(err))
    } finally {
      setUploadingKind(null)
    }
  }

  if (loading || !settings) {
    return (
      <div className="py-16 text-center text-xs text-zinc-400">
        正在加载安全与 GeoIP 配置...
      </div>
    )
  }

  return (
    <div className="page-enter space-y-4 pb-6">
      <PageHeader
        step="05"
        title="安全访问控制与离线 GeoIP 数据库"
        description="控制全站公开/私有访问边界、游客隐私脱敏策略、管理员凭证以及 MaxMind MMDB 与纯真国内离线 IP 库"
        actions={
          <Button
            variant="accent"
            size="sm"
            loading={saving}
            onClick={() => void handleSaveSettings()}
          >
            {!saving && <Save className="h-3.5 w-3.5" />}
            <span>保存访问设置</span>
          </Button>
        }
      />

      {/* Access Control & Privacy */}
      <SurfaceCard padding="md" className="space-y-3">
        <SectionHeader
          icon={<Shield className="h-3.5 w-3.5" />}
          title="站点标识与前台访问边界"
          subtitle="所有脱敏与访问保护均在服务端 API 与 SSE 层同步执行"
        />

        <div className="grid grid-cols-1 gap-3 pt-1 sm:grid-cols-2">
          <FieldInput
            label="站点标题"
            value={settings.siteName}
            onChange={(e) => setSettings({ ...settings, siteName: e.target.value })}
            placeholder="OwnCore.Ping"
          />
          <FieldInput
            label="离线 GeoIP 数据目录"
            mono
            value={settings.geoDir}
            onChange={(e) => setSettings({ ...settings, geoDir: e.target.value })}
            placeholder="./data/geo"
          />
        </div>

        <SettingRow
          borderTop
          label="全站强制登录（私有部署模式）"
          description="开启后，未登录访客无法访问公开监控大屏、API 及实时 SSE 流，将自动跳转至登录页"
          control={
            <ToggleSwitch
              checked={settings.requireLogin}
              onChange={(checked) =>
                setSettings({ ...settings, requireLogin: checked })
              }
            />
          }
        />

        <SettingRow
          borderTop
          label="游客默认强制隐私脱敏（默认开启）"
          description="开启后，未登录游客看到的域名、解析 IP、路由跳数 IP 与告警详情均由服务端自动打码，且不可关闭"
          control={
            <ToggleSwitch
              checked={settings.guestPrivacyMode}
              onChange={(checked) =>
                setSettings({ ...settings, guestPrivacyMode: checked })
              }
            />
          }
        />
      </SurfaceCard>

      {/* Admin Password Change */}
      <SurfaceCard padding="md" className="space-y-3.5">
        <SectionHeader
          icon={<KeyRound className="h-3.5 w-3.5" />}
          title="修改管理员登录密码"
          subtitle="密码使用 bcrypt 安全哈希存储于 SQLite，修改后立即生效"
        />
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
          <FieldInput
            label="当前密码"
            type="password"
            value={oldPassword}
            onChange={(e) => setOldPassword(e.target.value)}
            placeholder="请输入当前密码"
          />
          <FieldInput
            label="新密码（至少 8 位）"
            type="password"
            value={newPassword}
            onChange={(e) => setNewPassword(e.target.value)}
            placeholder="请输入新密码"
          />
          <FieldInput
            label="确认新密码"
            type="password"
            value={confirmPassword}
            onChange={(e) => setConfirmPassword(e.target.value)}
            placeholder="再次输入新密码"
          />
        </div>
        <div className="flex justify-end">
          <Button
            variant="primary"
            size="sm"
            loading={changingPwd}
            onClick={() => void handleChangePassword()}
          >
            更新管理员密码
          </Button>
        </div>
      </SurfaceCard>

      {/* Offline GeoIP / ASN MMDB + QQWry Management */}
      <SurfaceCard padding="md" className="space-y-4">
        <SectionHeader
          icon={<Database className="h-3.5 w-3.5" />}
          title="离线 GeoIP2 / ASN 与纯真国内 IP 库"
          subtitle="用于离线精准识别每跳路由与节点的国家、国内省市区运营商、ASN 与 CN2 GIA / 9929 / CMIN2 骨干网标签，支持热重载"
          right={
            <div className="flex flex-wrap items-center gap-2">
              <Button
                variant="secondary"
                size="xs"
                loading={refreshingGeo}
                disabled={downloadingGeo || uploadingKind !== null}
                onClick={() => void handleForceRefreshGeo()}
              >
                {!refreshingGeo && (
                  <RefreshCw className="h-3.5 w-3.5" strokeWidth={1.75} />
                )}
                <span>强制刷新归属数据</span>
              </Button>
              <Button
                variant="accent"
                size="xs"
                loading={downloadingTarget === 'all'}
                disabled={
                  refreshingGeo || (downloadingGeo && downloadingTarget !== 'all')
                }
                onClick={() => void handleDownloadGeo('all')}
              >
                {downloadingTarget !== 'all' && <Download className="h-3.5 w-3.5" />}
                <span>
                  {downloadingTarget === 'all' ? '正在多镜像下载...' : '一键在线更新全部'}
                </span>
              </Button>
            </div>
          }
        />

        {geoStatus && (
          <div className="grid grid-cols-1 gap-3 md:grid-cols-3">
            {/* Country MMDB */}
            <SurfaceCard
              padding="sm"
              tone="subtle"
              className="flex flex-col justify-between gap-2.5"
            >
              <div className="space-y-2.5">
                <div className="flex items-center justify-between gap-2">
                  <span className="truncate text-[13px] font-semibold text-zinc-900 dark:text-zinc-100">
                    Country 地理库 (country.mmdb)
                  </span>
                  <Badge
                    tone={geoStatus.countryLoaded ? 'emerald' : 'amber'}
                    dot
                    size="xs"
                  >
                    {geoStatus.countryLoaded ? '已加载' : '未就绪'}
                  </Badge>
                </div>
                <div className="num-tabular space-y-0.5 font-mono-code text-[11px] text-zinc-500 dark:text-zinc-400">
                  <div>
                    体积：
                    {geoStatus.countrySize > 0
                      ? formatBytes(geoStatus.countrySize)
                      : '—'}
                  </div>
                  <div>
                    更新：
                    {geoStatus.countryUpdatedAt
                      ? formatDateTime(geoStatus.countryUpdatedAt)
                      : '—'}
                  </div>
                </div>
                <p className="text-[11px] leading-snug text-zinc-500 dark:text-zinc-400">
                  负责全球 IPv4 / IPv6 国家与地区代码归属判定，支持地图汇聚与绕路识别。
                </p>
              </div>
              <div className="flex flex-wrap items-center gap-2 pt-1">
                <Button
                  variant="secondary"
                  size="xs"
                  loading={downloadingTarget === 'country'}
                  disabled={downloadingGeo && downloadingTarget !== 'country'}
                  onClick={() => void handleDownloadGeo('country')}
                >
                  {downloadingTarget !== 'country' && <Download className="h-3 w-3" />}
                  <span>在线下载</span>
                </Button>
                <input
                  ref={countryFileRef}
                  type="file"
                  accept=".mmdb"
                  className="hidden"
                  onChange={(e) => {
                    void handleUploadGeo('country', e.target.files?.[0])
                    e.target.value = ''
                  }}
                />
                <Button
                  variant="secondary"
                  size="xs"
                  loading={uploadingKind === 'country'}
                  onClick={() => countryFileRef.current?.click()}
                >
                  <Upload className="h-3 w-3" />
                  <span>本地上传 .mmdb</span>
                </Button>
              </div>
            </SurfaceCard>

            {/* ASN MMDB */}
            <SurfaceCard
              padding="sm"
              tone="subtle"
              className="flex flex-col justify-between gap-2.5"
            >
              <div className="space-y-2.5">
                <div className="flex items-center justify-between gap-2">
                  <span className="truncate text-[13px] font-semibold text-zinc-900 dark:text-zinc-100">
                    ASN 运营商库 (GeoLite2-ASN.mmdb)
                  </span>
                  <Badge
                    tone={geoStatus.asnLoaded ? 'emerald' : 'amber'}
                    dot
                    size="xs"
                  >
                    {geoStatus.asnLoaded ? '已加载' : '未就绪'}
                  </Badge>
                </div>
                <div className="num-tabular space-y-0.5 font-mono-code text-[11px] text-zinc-500 dark:text-zinc-400">
                  <div>
                    体积：
                    {geoStatus.asnSize > 0 ? formatBytes(geoStatus.asnSize) : '—'}
                  </div>
                  <div>
                    更新：
                    {geoStatus.asnUpdatedAt
                      ? formatDateTime(geoStatus.asnUpdatedAt)
                      : '—'}
                  </div>
                </div>
                <p className="text-[11px] leading-snug text-zinc-500 dark:text-zinc-400">
                  提供自治系统编号（ASN）与机构名称，用于识别 CN2 GIA / 9929 / CMIN2 骨干网。
                </p>
              </div>
              <div className="flex flex-wrap items-center gap-2 pt-1">
                <Button
                  variant="secondary"
                  size="xs"
                  loading={downloadingTarget === 'asn'}
                  disabled={downloadingGeo && downloadingTarget !== 'asn'}
                  onClick={() => void handleDownloadGeo('asn')}
                >
                  {downloadingTarget !== 'asn' && <Download className="h-3 w-3" />}
                  <span>在线下载</span>
                </Button>
                <input
                  ref={asnFileRef}
                  type="file"
                  accept=".mmdb"
                  className="hidden"
                  onChange={(e) => {
                    void handleUploadGeo('asn', e.target.files?.[0])
                    e.target.value = ''
                  }}
                />
                <Button
                  variant="secondary"
                  size="xs"
                  loading={uploadingKind === 'asn'}
                  onClick={() => asnFileRef.current?.click()}
                >
                  <Upload className="h-3 w-3" />
                  <span>本地上传 .mmdb</span>
                </Button>
              </div>
            </SurfaceCard>

            {/* QQWry Domestic China IP DB */}
            <SurfaceCard
              padding="sm"
              tone="subtle"
              className="flex flex-col justify-between gap-2.5"
            >
              <div className="space-y-2.5">
                <div className="flex items-center justify-between gap-2">
                  <span className="truncate text-[13px] font-semibold text-zinc-900 dark:text-zinc-100">
                    纯真国内 IP 库 (qqwry.dat)
                  </span>
                  <Badge
                    tone={geoStatus.qqwryLoaded ? 'emerald' : 'amber'}
                    dot
                    size="xs"
                  >
                    {geoStatus.qqwryLoaded ? '已加载' : '未就绪'}
                  </Badge>
                </div>
                <div className="num-tabular space-y-0.5 font-mono-code text-[11px] text-zinc-500 dark:text-zinc-400">
                  <div>
                    体积：
                    {geoStatus.qqwrySize && geoStatus.qqwrySize > 0
                      ? formatBytes(geoStatus.qqwrySize)
                      : '—'}
                  </div>
                  <div className="truncate" title={geoStatus.qqwryVersion || ''}>
                    版本：{geoStatus.qqwryVersion || '—'}
                  </div>
                  <div>
                    记录数：
                    {geoStatus.qqwryRecordCount
                      ? geoStatus.qqwryRecordCount.toLocaleString()
                      : '—'}
                  </div>
                  <div>
                    更新：
                    {geoStatus.qqwryUpdatedAt
                      ? formatDateTime(geoStatus.qqwryUpdatedAt)
                      : '—'}
                  </div>
                </div>
                <p className="text-[11px] leading-snug text-zinc-500 dark:text-zinc-400">
                  针对国内 IPv4 自动补充省/市/区及运营商详情，数据源兼容 out0fmemory/qqwry.dat
                </p>
              </div>
              <div className="flex flex-wrap items-center gap-2 pt-1">
                <Button
                  variant="secondary"
                  size="xs"
                  loading={downloadingTarget === 'qqwry'}
                  disabled={downloadingGeo && downloadingTarget !== 'qqwry'}
                  onClick={() => void handleDownloadGeo('qqwry')}
                >
                  {downloadingTarget !== 'qqwry' && <Download className="h-3 w-3" />}
                  <span>在线下载</span>
                </Button>
                <input
                  ref={qqwryFileRef}
                  type="file"
                  accept=".dat"
                  className="hidden"
                  onChange={(e) => {
                    void handleUploadGeo('qqwry', e.target.files?.[0])
                    e.target.value = ''
                  }}
                />
                <Button
                  variant="secondary"
                  size="xs"
                  loading={uploadingKind === 'qqwry'}
                  onClick={() => qqwryFileRef.current?.click()}
                >
                  <Upload className="h-3 w-3" />
                  <span>本地上传 .dat</span>
                </Button>
              </div>
            </SurfaceCard>
          </div>
        )}
      </SurfaceCard>
    </div>
  )
}
