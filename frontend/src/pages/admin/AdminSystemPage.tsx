import { useEffect, useRef, useState } from 'react'
import {
  CheckCircle2,
  Database,
  Download,
  ExternalLink,
  FileCheck2,
  KeyRound,
  RefreshCw,
  RotateCcw,
  Save,
  Shield,
  Upload,
} from 'lucide-react'
import { api } from '../../api/client'
import { SiteFooter } from '../../components/SiteFooter'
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
import {
  checkIcpNumberFormat,
  checkPublicSecurityFormat,
  DEFAULT_ICP_URL,
  extractPublicSecurityCode,
  isOfficialMiitUrl,
  resolveIcpUrl,
  resolvePublicSecurityUrl,
  sanitizeFilingText,
} from '../../utils/icp'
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
    const cleanedIcpNumber = sanitizeFilingText(settings.icpNumber)
    const cleanedMpsNumber = sanitizeFilingText(settings.publicSecurityNumber)
    if (settings.icpEnabled && !cleanedIcpNumber && !cleanedMpsNumber) {
      onNotify(
        'warning',
        '请填写备案号后再开启展示',
        '开启底部备案展示时，需至少填写工信部 ICP 备案号或公安联网备案号',
      )
      return
    }
    setSaving(true)
    try {
      const payload: SystemSettings = {
        ...settings,
        icpNumber: cleanedIcpNumber,
        icpUrl: resolveIcpUrl(settings.icpUrl),
        publicSecurityNumber: cleanedMpsNumber,
      }
      const res = await api.updateAdminSettings(payload)
      setSettings(res.settings)
      onSettingsChanged(res.settings)
      onNotify('success', '站点、备案与访问控制设置已保存')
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

  const icpNumberClean = sanitizeFilingText(settings.icpNumber)
  const mpsNumberClean = sanitizeFilingText(settings.publicSecurityNumber)
  const hasAnyFilingRecord = Boolean(icpNumberClean || mpsNumberClean)
  const icpFormat = checkIcpNumberFormat(settings.icpNumber)
  const mpsFormat = checkPublicSecurityFormat(settings.publicSecurityNumber)
  const resolvedIcpLink = resolveIcpUrl(settings.icpUrl)
  const officialMiitLink = isOfficialMiitUrl(settings.icpUrl)
  const extractedMpsCode = extractPublicSecurityCode(settings.publicSecurityNumber)
  const resolvedMpsLink = resolvePublicSecurityUrl(settings.publicSecurityNumber)

  return (
    <div className="page-enter space-y-4 pb-6">
      <PageHeader
        step="07"
        title="安全访问控制、底部备案与离线 GeoIP"
        description="控制全站公开/私有访问边界、游客隐私脱敏策略、可选底部 ICP / 公安联网备案合规展示、管理员凭证以及离线 IP 库"
        actions={
          <Button
            variant="accent"
            size="sm"
            loading={saving}
            onClick={() => void handleSaveSettings()}
          >
            {!saving && <Save className="h-3.5 w-3.5" />}
            <span>保存站点与访问设置</span>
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

      {/* Compliant Bottom ICP / Public Security Filing Configuration */}
      <SurfaceCard padding="md" className="space-y-3.5">
        <SectionHeader
          icon={<FileCheck2 className="h-3.5 w-3.5" />}
          title="底部合规备案展示（ICP / 公安联网备案）"
          subtitle="可选按照工信部与公安机关联网备案展示规范，在公开监控台及登录页底部居中展示备案号并跳转官方核验平台"
          right={
            <Badge
              tone={
                settings.icpEnabled
                  ? hasAnyFilingRecord
                    ? 'emerald'
                    : 'amber'
                  : 'neutral'
              }
              dot
              size="xs"
            >
              {settings.icpEnabled
                ? hasAnyFilingRecord
                  ? '已开启展示'
                  : '待填写备案号'
                : '未启用'}
            </Badge>
          }
        />

        <SettingRow
          borderTop
          label="启用底部备案信息栏"
          description="关闭时前台不渲染底部备案栏，不占用监测视图空间；开启后即使处于游客隐私脱敏或全站强制登录模式，备案号仍会按合规要求公开可见"
          control={
            <ToggleSwitch
              checked={Boolean(settings.icpEnabled)}
              onChange={(checked) =>
                setSettings({
                  ...settings,
                  icpEnabled: checked,
                  icpUrl: settings.icpUrl?.trim() ? settings.icpUrl : DEFAULT_ICP_URL,
                })
              }
            />
          }
        />

        {!settings.icpEnabled && hasAnyFilingRecord && (
          <div className="rounded-xl border border-zinc-200/80 bg-zinc-50/75 px-3 py-2 text-[11.5px] text-zinc-500 dark:border-white/[0.07] dark:bg-white/[0.03] dark:text-zinc-400">
            已暂存备案信息：
            <span className="num-tabular font-medium text-zinc-700 dark:text-zinc-200">
              {[icpNumberClean, mpsNumberClean].filter(Boolean).join(' · ')}
            </span>
            （开启上方开关并保存后将在页面底部展示）
          </div>
        )}

        {settings.icpEnabled && (
          <div className="space-y-3.5 border-t border-zinc-200/75 pt-3.5 dark:border-white/[0.06]">
            <div className="grid grid-cols-1 gap-3.5 sm:grid-cols-2">
              <FieldInput
                label="工信部 ICP 备案号"
                value={settings.icpNumber ?? ''}
                maxLength={128}
                onChange={(e) =>
                  setSettings({ ...settings, icpNumber: e.target.value })
                }
                placeholder="例如：京ICP备2024000001号-1"
                hint={
                  icpFormat === 'standard'
                    ? '格式符合工信部 ICP 备案号展示规范'
                    : icpFormat === 'custom'
                      ? '请确认与管局核发一致：常规省份需带网站序号（如 京ICP备XXXXXXXX号-1），广东省可填主体备案号'
                      : '一般省份需填写带网站序号的备案号（如 京ICP备XXXXXXXX号-1），广东省可填主体备案号'
                }
              />

              <div className="flex flex-col gap-1">
                <div className="flex items-center justify-between gap-2">
                  <label
                    htmlFor="icp-url-input"
                    className="text-[11.5px] font-medium text-zinc-700 dark:text-zinc-300"
                  >
                    工信部官方核验链接
                  </label>
                  {resolvedIcpLink !== DEFAULT_ICP_URL && (
                    <button
                      type="button"
                      onClick={() =>
                        setSettings({ ...settings, icpUrl: DEFAULT_ICP_URL })
                      }
                      className="inline-flex cursor-pointer items-center gap-1 text-[11px] font-medium text-blue-600 transition hover:text-blue-500 dark:text-blue-400 dark:hover:text-blue-300"
                    >
                      <RotateCcw className="h-3 w-3" strokeWidth={1.75} />
                      <span>恢复官方链接</span>
                    </button>
                  )}
                </div>
                <FieldInput
                  id="icp-url-input"
                  mono
                  value={settings.icpUrl ?? DEFAULT_ICP_URL}
                  maxLength={256}
                  onChange={(e) =>
                    setSettings({ ...settings, icpUrl: e.target.value })
                  }
                  placeholder={DEFAULT_ICP_URL}
                  hint={
                    officialMiitLink
                      ? '工信部规范要求链接至 https://beian.miit.gov.cn/（留空自动恢复官方链接）'
                      : '注意：当前链接非工信部官方域名 beian.miit.gov.cn，可能无法通过通管局核查，建议恢复官方链接'
                  }
                />
              </div>

              <FieldInput
                label="公安机关联网备案号（选填）"
                containerClassName="sm:col-span-2"
                value={settings.publicSecurityNumber ?? ''}
                maxLength={128}
                onChange={(e) =>
                  setSettings({
                    ...settings,
                    publicSecurityNumber: e.target.value,
                  })
                }
                placeholder="例如：京公网安备 11010502000001号"
                hint={
                  mpsFormat === 'standard' && extractedMpsCode
                    ? `格式符合公安联网备案规范，将自动提取编号 ${extractedMpsCode} 并链接至全国互联网安全管理服务平台`
                    : extractedMpsCode
                      ? `已提取备案编号 ${extractedMpsCode}，点击将跳转：${resolvedMpsLink}`
                      : '选填；填写后将自动提取备案编号并链接至 https://beian.mps.gov.cn/'
                }
              />
            </div>

            {/* Live Footer Compliance Preview */}
            <SurfaceCard padding="sm" tone="subtle" className="space-y-2.5">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                  <span className="text-[11.5px] font-semibold text-zinc-700 dark:text-zinc-200">
                    前台底部展示实时预览
                  </span>
                  {icpFormat === 'standard' && (
                    <Badge tone="emerald" size="xs">
                      <CheckCircle2 className="h-3 w-3" strokeWidth={1.75} />
                      <span>ICP 格式规范</span>
                    </Badge>
                  )}
                </div>
                <div className="flex flex-wrap items-center gap-3 text-[11px] text-zinc-500 dark:text-zinc-400">
                  <a
                    href={resolvedIcpLink}
                    target="_blank"
                    rel="noopener noreferrer nofollow"
                    className="inline-flex items-center gap-1 transition hover:text-zinc-900 dark:hover:text-zinc-100"
                  >
                    <span>核验工信部链接</span>
                    <ExternalLink className="h-3 w-3" strokeWidth={1.75} />
                  </a>
                  {mpsNumberClean && (
                    <a
                      href={resolvedMpsLink}
                      target="_blank"
                      rel="noopener noreferrer nofollow"
                      className="inline-flex items-center gap-1 transition hover:text-zinc-900 dark:hover:text-zinc-100"
                    >
                      <span>核验网安链接</span>
                      <ExternalLink className="h-3 w-3" strokeWidth={1.75} />
                    </a>
                  )}
                </div>
              </div>

              {hasAnyFilingRecord ? (
                <SiteFooter
                  preview
                  enabled
                  icpNumber={settings.icpNumber}
                  icpUrl={settings.icpUrl}
                  publicSecurityNumber={settings.publicSecurityNumber}
                />
              ) : (
                <div className="rounded-xl border border-dashed border-zinc-300/80 px-4 py-2.5 text-center text-[11.5px] text-zinc-400 dark:border-white/[0.1] dark:text-zinc-500">
                  输入工信部 ICP 备案号或公安联网备案号后，此处将实时呈现底部居中展示效果
                </div>
              )}

              <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5 text-[11px] text-zinc-500 dark:text-zinc-400">
                <span>
                  合规要点：置于首页与登录页底部居中 · 新窗口直达官方查询域名 · 不受游客脱敏影响
                </span>
                <Button
                  variant="primary"
                  size="xs"
                  loading={saving}
                  onClick={() => void handleSaveSettings()}
                >
                  {!saving && <Save className="h-3 w-3" />}
                  <span>保存备案配置</span>
                </Button>
              </div>
            </SurfaceCard>
          </div>
        )}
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
                  针对国内 IPv4 自动补充省/市/区及运营商详情，数据源使用 metowolf/qqwry.dat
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
