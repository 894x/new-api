/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import {
  BrainIcon,
  CircleDollarSign,
  Gauge,
  HardDrive,
  Mail,
  MessageCircleWarning,
  Network,
  RadioTower,
  ScrollText,
  ServerCog,
  Settings2,
  Webhook,
} from '@/components/icons'

import { SystemBehaviorSection } from '../general/system-behavior-section'
import { TemporaryMediaSection } from '../general/temporary-media-section'
import { BalancePatrolSettingsSection } from '../integrations/balance-patrol-settings-section'
import { EmailSettingsSection } from '../integrations/email-settings-section'
import { EventHooksSection } from '../integrations/event-hooks'
import { MonitoringSettingsSection } from '../integrations/monitoring-settings-section'
import { WecomAIBotSettingsSection } from '../integrations/wecom-aibot-settings-section'
import { WecomBotSettingsSection } from '../integrations/wecom-bot-settings-section'
import { WorkerSettingsSection } from '../integrations/worker-settings-section'
import { LogSettingsSection } from '../maintenance/log-settings-section'
import { PerformanceSection } from '../maintenance/performance-section'
import { UpdateCheckerSection } from '../maintenance/update-checker-section'
import type { OperationsSettings } from '../types'
import { createSectionRegistry } from '../utils/section-registry'

const OPERATIONS_SECTIONS = [
  {
    // Keep existing operations bookmarks working.
    id: 'seedance-media',
    icon: HardDrive,
    titleKey: 'Temporary media conversion and storage',
    build: (settings: OperationsSettings) => (
      <TemporaryMediaSection
        videoMaxMB={settings['asset_storage_setting.seedance_video_max_mb']}
        mediaMaxMB={settings['asset_storage_setting.seedance_media_max_mb']}
      />
    ),
  },
  {
    id: 'behavior',
    icon: Settings2,
    titleKey: 'System Behavior',
    build: (settings: OperationsSettings) => (
      <SystemBehaviorSection
        defaultValues={{
          DefaultCollapseSidebar: settings.DefaultCollapseSidebar,
          DemoSiteEnabled: settings.DemoSiteEnabled,
          SelfUseModeEnabled: settings.SelfUseModeEnabled,
        }}
      />
    ),
  },
  {
    id: 'alerts',
    icon: RadioTower,
    titleKey: 'Monitoring & Alerts',
    build: (settings: OperationsSettings) => (
      <MonitoringSettingsSection
        defaultValues={{
          'perf_metrics_setting.enabled':
            settings['perf_metrics_setting.enabled'] ?? true,
          'perf_metrics_setting.flush_interval':
            settings['perf_metrics_setting.flush_interval'] ?? 5,
          'perf_metrics_setting.bucket_time':
            settings['perf_metrics_setting.bucket_time'] ?? '5min',
          'perf_metrics_setting.retention_days':
            settings['perf_metrics_setting.retention_days'] ?? 0,
        }}
      />
    ),
  },
  {
    id: 'event-hooks',
    icon: Webhook,
    titleKey: 'Event hooks',
    build: () => <EventHooksSection />,
  },
  {
    id: 'wecom-bot',
    icon: MessageCircleWarning,
    titleKey: 'WeCom Channel Alert Bot',
    build: (settings: OperationsSettings) => (
      <WecomBotSettingsSection
        defaultValues={{
          'wecom_bot_setting.enabled':
            settings['wecom_bot_setting.enabled'] ?? false,
          'wecom_bot_setting.error_notify_enabled':
            settings['wecom_bot_setting.error_notify_enabled'] ?? true,
          'wecom_bot_setting.error_cooldown_minutes':
            settings['wecom_bot_setting.error_cooldown_minutes'] ?? 10,
          'wecom_bot_setting.disable_notify_enabled':
            settings['wecom_bot_setting.disable_notify_enabled'] ?? true,
          'wecom_bot_setting.enable_notify_enabled':
            settings['wecom_bot_setting.enable_notify_enabled'] ?? true,
        }}
      />
    ),
  },
  {
    id: 'balance-patrol',
    icon: CircleDollarSign,
    titleKey: 'Balance Patrol',
    build: (settings: OperationsSettings) => (
      <BalancePatrolSettingsSection
        defaultValues={{
          'balance_patrol_setting.channel_enabled':
            settings['balance_patrol_setting.channel_enabled'] ?? false,
          'balance_patrol_setting.channel_minutes':
            settings['balance_patrol_setting.channel_minutes'] ?? 30,
          'balance_patrol_setting.low_balance_threshold':
            settings['balance_patrol_setting.low_balance_threshold'] ?? 1,
          'balance_patrol_setting.disable_on_zero_balance':
            settings['balance_patrol_setting.disable_on_zero_balance'] ?? true,
          'balance_patrol_setting.user_enabled':
            settings['balance_patrol_setting.user_enabled'] ?? false,
          'balance_patrol_setting.user_minutes':
            settings['balance_patrol_setting.user_minutes'] ?? 30,
          'balance_patrol_setting.user_monitor_list':
            settings['balance_patrol_setting.user_monitor_list'] ?? '',
          'balance_patrol_setting.user_min_quota':
            settings['balance_patrol_setting.user_min_quota'] ?? 0,
          'balance_patrol_setting.user_list_limit':
            settings['balance_patrol_setting.user_list_limit'] ?? 20,
          'balance_patrol_setting.critical_balance_threshold':
            settings['balance_patrol_setting.critical_balance_threshold'] ?? 0,
          'balance_patrol_setting.watchdog_enabled':
            settings['balance_patrol_setting.watchdog_enabled'] ?? false,
          'balance_patrol_setting.watchdog_minutes':
            settings['balance_patrol_setting.watchdog_minutes'] ?? 10,
          'balance_patrol_setting.watchdog_threshold':
            settings['balance_patrol_setting.watchdog_threshold'] ?? 10,
        }}
      />
    ),
  },
  {
    id: 'wecom-aibot',
    icon: BrainIcon,
    titleKey: 'WeCom AI Bot',
    build: () => <WecomAIBotSettingsSection />,
  },
  {
    id: 'email',
    icon: Mail,
    titleKey: 'Email & Notifications',
    build: (settings: OperationsSettings) => (
      <EmailSettingsSection
        defaultValues={{
          QuotaRemindEnabled: settings.QuotaRemindEnabled,
          QuotaRemindThreshold: settings.QuotaRemindThreshold,
          EmailProvider: settings.EmailProvider,
          ResendApiKey: settings.ResendApiKey,
          ResendKeyConfigured: settings.ResendKeyConfigured,
          ResendFrom: settings.ResendFrom,
          SMTPServer: settings.SMTPServer,
          SMTPPort: settings.SMTPPort,
          SMTPAccount: settings.SMTPAccount,
          SMTPFrom: settings.SMTPFrom,
          SMTPToken: settings.SMTPToken,
          SMTPSSLEnabled: settings.SMTPSSLEnabled,
          SMTPStartTLSEnabled: settings.SMTPStartTLSEnabled,
          SMTPInsecureSkipVerify: settings.SMTPInsecureSkipVerify,
          SMTPForceAuthLogin: settings.SMTPForceAuthLogin,
        }}
      />
    ),
  },
  {
    id: 'worker',
    icon: Network,
    titleKey: 'Worker Proxy',
    build: (settings: OperationsSettings) => (
      <WorkerSettingsSection
        defaultValues={{
          WorkerUrl: settings.WorkerUrl,
          WorkerValidKey: settings.WorkerValidKey,
          WorkerAllowHttpImageRequestEnabled:
            settings.WorkerAllowHttpImageRequestEnabled,
        }}
      />
    ),
  },
  {
    id: 'logs',
    icon: ScrollText,
    titleKey: 'Log Maintenance',
    build: (settings: OperationsSettings) => (
      <LogSettingsSection
        defaultValues={{
          LogFilterStatusCodes: settings.LogFilterStatusCodes,
          LogConsumeEnabled: Boolean(settings.LogConsumeEnabled),
          'log_setting.user_export_enabled':
            settings['log_setting.user_export_enabled'] ?? true,
          'log_setting.max_range_days':
            settings['log_setting.max_range_days'] ?? 365,
        }}
      />
    ),
  },
  {
    id: 'performance',
    icon: Gauge,
    titleKey: 'Performance',
    build: (settings: OperationsSettings) => (
      <PerformanceSection
        defaultValues={{
          'performance_setting.disk_cache_enabled':
            settings['performance_setting.disk_cache_enabled'] ?? false,
          'performance_setting.disk_cache_threshold_mb':
            settings['performance_setting.disk_cache_threshold_mb'] ?? 10,
          'performance_setting.disk_cache_max_size_mb':
            settings['performance_setting.disk_cache_max_size_mb'] ?? 1024,
          'performance_setting.disk_cache_path':
            settings['performance_setting.disk_cache_path'] ?? '',
          'performance_setting.monitor_enabled':
            settings['performance_setting.monitor_enabled'] ?? false,
          'performance_setting.monitor_cpu_threshold':
            settings['performance_setting.monitor_cpu_threshold'] ?? 90,
          'performance_setting.monitor_memory_threshold':
            settings['performance_setting.monitor_memory_threshold'] ?? 90,
          'performance_setting.monitor_disk_threshold':
            settings['performance_setting.monitor_disk_threshold'] ?? 95,
        }}
      />
    ),
  },
  {
    id: 'update-checker',
    icon: ServerCog,
    titleKey: 'System maintenance',
    build: (
      _settings: OperationsSettings,
      currentVersion?: string | null,
      startTime?: number | null
    ) => (
      <UpdateCheckerSection
        currentVersion={currentVersion}
        startTime={startTime}
      />
    ),
  },
] as const

export type OperationsSectionId = (typeof OPERATIONS_SECTIONS)[number]['id']

const operationsRegistry = createSectionRegistry<
  OperationsSectionId,
  OperationsSettings,
  [string | null | undefined, number | null | undefined]
>({
  sections: OPERATIONS_SECTIONS,
  defaultSection: 'behavior',
  basePath: '/system-settings/operations',
  urlStyle: 'path',
})

export const OPERATIONS_SECTION_IDS = operationsRegistry.sectionIds
export const OPERATIONS_DEFAULT_SECTION = operationsRegistry.defaultSection
export const getOperationsSectionNavItems =
  operationsRegistry.getSectionNavItems
export const getOperationsSectionContent = operationsRegistry.getSectionContent
export const getOperationsSectionMeta = operationsRegistry.getSectionMeta
