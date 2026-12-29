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
import { z } from 'zod'

import type { RateLimitSnapshot } from '@/components/rate-limit-usage'

// ============================================================================
// Channel Schema & Types
// ============================================================================

export const channelInfoSchema = z.object({
  is_multi_key: z.boolean().default(false),
  multi_key_size: z.number().default(0),
  multi_key_managed: z.boolean().optional(),
  multi_key_balance_tracked: z.boolean().optional(),
  multi_key_status_list: z.record(z.string(), z.number()).optional(),
  multi_key_disabled_reason: z.record(z.string(), z.string()).optional(),
  multi_key_disabled_time: z.record(z.string(), z.number()).optional(),
  multi_key_polling_index: z.number().default(0),
  multi_key_mode: z.enum(['random', 'polling']).default('random'),
})

export type ChannelInfo = z.infer<typeof channelInfoSchema>

export const channelSchema = z.object({
  id: z.number(),
  type: z.number(),
  key: z.string(),
  openai_organization: z.string().nullish(),
  test_model: z.string().nullish(),
  monitor_config: z.string().nullish(),
  status: z.number(), // 1: enabled, 0: manual disabled, 2: auto disabled
  name: z.string(),
  weight: z.number().nullish(),
  created_time: z.number(),
  test_time: z.number(),
  response_time: z.number(), // in milliseconds
  base_url: z.string().nullish(),
  other: z.string().default(''),
  balance: z.number().default(0), // in USD
  balance_updated_time: z.number(),
  models: z.string().default(''),
  group: z.string().default('default'),
  used_quota: z.number().default(0),
  model_mapping: z.string().nullish(),
  status_code_mapping: z.string().nullish(),
  priority: z.number().nullish(),
  cost_discount: z.number().nullish(),
  invoice_vat_rate: z.number().nullish(),
  rpm: z.number().nullish(),
  tpm: z.number().nullish(),
  auto_ban: z.number().nullish(),
  other_info: z.string().default(''),
  tag: z.string().nullish(),
  setting: z.string().nullish(),
  param_override: z.string().nullish(),
  header_override: z.string().nullish(),
  remark: z.string().default(''),
  max_input_tokens: z.number().default(0),
  channel_info: channelInfoSchema.default({
    is_multi_key: false,
    multi_key_size: 0,
    multi_key_polling_index: 0,
    multi_key_mode: 'random',
  }),
  settings: z.string().default('{}'), // other_settings JSON
})

export type Channel = z.infer<typeof channelSchema>

export type CostExpressionMode = 'task_expr' | 'tiered_expr'
export type CostUnit =
  | 'per_second'
  | 'per_request'
  | 'per_image'
  | CostExpressionMode

export interface ModelRoutingOverride {
  capacity?: RateLimitSnapshot
  channel_id: number
  channel_name: string
  channel_type: number
  channel_status: number
  model: string
  default_priority: number
  default_weight: number
  priority_override: number | null
  weight_override: number | null
  effective_priority: number
  effective_weight: number
  default_rpm?: number
  default_tpm?: number
  rpm_override?: number | null
  tpm_override?: number | null
  effective_rpm?: number
  effective_tpm?: number
  default_cost_discount?: number | null
  cost_discount_override?: number | null
  cost_unit_override?: CostUnit | null
  cost_expression_override?: string | null
  cost_price_override?: number | null
  effective_cost_discount?: number | null
  cost_discount_source?: 'unknown' | 'channel' | 'model'
}

export type ModelRoutingOverridePatch = Pick<
  ModelRoutingOverride,
  | 'channel_id'
  | 'model'
  | 'priority_override'
  | 'weight_override'
  | 'rpm_override'
  | 'tpm_override'
  | 'cost_discount_override'
  | 'cost_unit_override'
  | 'cost_price_override'
  | 'cost_expression_override'
> & { preserve_routing?: boolean }

// ============================================================================
// Channel Settings Types
// ============================================================================

export interface ChannelSettings {
  task_plugin_key?: string
  task_extend_plugin_keys?: string[]
  force_format?: boolean
  thinking_to_content?: boolean
  ollama_native_claude?: boolean
  proxy?: string
  pass_through_body_enabled?: boolean
  responses_websocket_enabled?: boolean
  stream_response_headers?: string[]
  response_header_override?: Record<
    string,
    string | null | { from_body: string }
  >
  response_body_override?: Record<string, unknown>
  system_prompt?: string
  system_prompt_override?: boolean
  http_protocol?: 'auto' | 'http1' | string
  http2_connection_shards?: number
  http1_large_body_enabled?: boolean
  http1_large_body_threshold_bytes?: number
  tls_insecure_skip_verify?: boolean
}

export interface ChannelOtherSettings {
  cache_write_simulation?: {
    enabled: boolean
    min_input_tokens: number
    percentage: number
    ttl?: '5m' | '1h'
  }
  azure_responses_version?: string
  vertex_key_type?: 'json' | 'api_key'
  doubao_video_api_mode?: 'v3' | 'video_generations' | 'custom'
  doubao_video_submit_path?: string
  doubao_video_fetch_path?: string
  vertex_project_id?: string
  vertex_api_version?: 'v1' | 'v1beta1'
  openrouter_enterprise?: boolean
  aws_key_type?: 'ak_sk' | 'api_key'
  aws_api_type?: 'invoke_model' | 'mantle'
  allow_service_tier?: boolean
  disable_store?: boolean
  allow_safety_identifier?: boolean
  allow_include_obfuscation?: boolean
  allow_inference_geo?: boolean
  allow_speed?: boolean
  claude_beta_query?: boolean
  ollama_openai_chat?: boolean
  disable_task_polling_sleep?: boolean
  seedance_base64_video_to_url?: boolean
  upstream_model_update_check_enabled?: boolean
  upstream_model_update_auto_sync_enabled?: boolean
  upstream_model_update_ignored_models?: string[]
  upstream_model_update_last_check_time?: number
  upstream_model_update_last_detected_models?: string[]
  advanced_custom?: AdvancedCustomConfig
  parameter_capabilities?: ParameterCapabilityConfig
}

export type ParameterCapabilityAction = 'reject' | 'drop' | 'clamp'

export const IMAGE_TRANSFORMS = {
  image_to_jpeg: 'JPEG',
  image_to_png: 'PNG',
  image_to_gif: 'GIF',
  image_to_webp: 'WebP',
  image_to_bmp: 'BMP',
  image_to_heic: 'HEIC',
  image_to_heif: 'HEIF',
} as const

export type ParameterPolicyScope = 'model' | 'user' | 'channel'

export interface ParameterCapability {
  media?: VideoMediaCapability
  accepted_formats?: string[]
  transform?:
    | keyof typeof IMAGE_TRANSFORMS
    | 'none'
    | 'image_url_to_base64'
    | 'audio_url_to_base64'
    | 'video_url_to_base64'
  supported?: boolean
  required?: boolean
  non_empty?: boolean
  min?: number
  max?: number
  allowed_values?: string[]
  on_violation?: ParameterCapabilityAction
  participate_in_selection?: boolean
  selection_path?: string
}

export interface VideoMediaCapability {
  kind?: 'video'
  formats?: Partial<
    Record<'url' | 'base64', { supported?: boolean; max_media_bytes?: number }>
  >
  conversions?: { url_to_base64?: boolean; base64_to_url?: boolean }
}

export interface ModelParameterCapabilityRule {
  name?: string
  selector: {
    type: 'pattern' | 'exact'
    value: string
  }
  parameters: Record<string, ParameterCapability>
}

export interface ParameterCapabilityTemplate {
  name: string
  model: string
  version?: string
  documentation?: string
  parameters: Record<string, ParameterCapability>
}

export interface ParameterCapabilityTemplateSource {
  name: string
  channelTypes?: number[]
  pluginKey?: string
  templates: ParameterCapabilityTemplate[]
}

export interface ParameterCapabilityConfig {
  defaults?: Record<string, ParameterCapability>
  rules?: ModelParameterCapabilityRule[]
}

export interface AdvancedCustomConfig {
  advanced_routes?: AdvancedCustomRoute[]
}

export interface AdvancedCustomRoute {
  incoming_path?: string
  upstream_path?: string
  converter?: AdvancedCustomConverter
  models?: string[]
  auth?: AdvancedCustomRouteAuth
  pass_through_body_enabled?: boolean
}

export interface AdvancedCustomRouteAuth {
  type?: AdvancedCustomAuthType
  name?: string
  value?: string
}

export type AdvancedCustomConverter =
  | 'none'
  | 'anthropic_messages_to_openai_chat_completions'
  | 'openai_chat_completions_to_anthropic_messages'
  | 'openai_chat_completions_to_openai_responses'
  | 'openai_responses_to_openai_chat_completions'
  | 'openai_responses_to_gemini_generate_content'
  | 'gemini_generate_content_to_openai_chat_completions'
  | 'openai_chat_completions_to_gemini_generate_content'
  | 'claude_messages_to_openai_responses'
  | 'gemini_generate_content_to_openai_responses'

export type AdvancedCustomAuthType = 'none' | 'header' | 'query'

// ============================================================================
// API Response Types
// ============================================================================

export interface GetChannelsResponse {
  success: boolean
  message?: string
  data?: {
    items: Channel[]
    total: number
    page: number
    page_size: number
    type_counts?: Record<string, number>
  }
}

export interface SearchChannelsResponse {
  success: boolean
  message?: string
  data?: {
    items: Channel[]
    total: number
    type_counts?: Record<string, number>
  }
}

export interface GetChannelResponse {
  success: boolean
  message?: string
  data?: Channel
}

export interface ModelRoutingOverridesResponse {
  success: boolean
  message?: string
  data?: ModelRoutingOverride[]
}

export interface ChannelOpsResponse {
  success: boolean
  message?: string
  data?: {
    retry_times: number
    request_policy?: {
      automatic_disable: boolean
      source: string
    }
  }
}

export interface ChannelTestResponse {
  success: boolean
  message?: string
  error_code?: string
  time?: number
  data?: {
    response_time?: number
    error?: string
  }
}

export interface ChannelBalanceResponse {
  success: boolean
  message?: string
  balance?: number
  currency?: string
  response_summary?: string
}

export interface FetchModelsResponse {
  success: boolean
  message?: string
  data?: string[]
}

export interface CopyChannelResponse {
  success: boolean
  message?: string
  data?: {
    id: number
  }
}

// ============================================================================
// Multi-Key Management Types
// ============================================================================

export interface KeyStatus {
  index: number
  status: number // 1: enabled, 2: manual disabled, 3: auto disabled
  disabled_time?: number
  reason?: string
  key_preview?: string
  key_id: string
  remark: string
  balance_enabled: boolean
  balance_usd: string
  reserved_usd: string
  consumed_usd: string
  recharged_usd: string
  discount: number
  max_concurrency: number
  concurrency: number
}

export interface KeyHistoryEntry {
  id: number
  type: 'recharge' | 'adjust' | 'consume'
  amount_usd: string
  cost_usd: string
  concurrency: number
  discount: number
  balance_usd: string
  operator_id: number
  created_at: number
  note: string
}

export interface MultiKeyRouting {
  mode: 'random' | 'polling'
  prefix_enabled: boolean
  release_on_submit: boolean
}

export type MultiKeyConfirmAction = {
  type:
    | 'enable'
    | 'disable'
    | 'delete'
    | 'enable-all'
    | 'disable-all'
    | 'delete-disabled'
  keyIndex?: number
}

export interface MultiKeyStatusResponse {
  success: boolean
  message?: string
  data: MultiKeyRouting & {
    available_count: number
    balance_tracked: boolean
    total_count: number
    balance_usd: string
    consumed_usd: string
    concurrency: number
    max_concurrency: number
    keys: KeyStatus[]
    total: number
    page: number
    page_size: number
    total_pages: number
    enabled_count: number
    manual_disabled_count: number
    auto_disabled_count: number
  }
}

// ============================================================================
// API Request Parameters
// ============================================================================

export type ChannelSortBy =
  | 'id'
  | 'name'
  | 'priority'
  | 'balance'
  | 'response_time'
  | 'test_time'

export type ChannelSortOrder = 'asc' | 'desc'

export interface GetChannelsParams {
  p?: number
  page_size?: number
  status?: string // 'enabled', 'disabled', or empty for all
  type?: number
  capability?: string
  group?: string
  id_sort?: boolean
  tag_mode?: boolean
  sort_by?: ChannelSortBy
  sort_order?: ChannelSortOrder
}

export interface SearchChannelsParams extends GetChannelsParams {
  keyword?: string
  model?: string
}

export interface ChannelTestParams {
  test_model?: string
}

export interface CopyChannelParams {
  suffix?: string
  reset_balance?: boolean
}

export type MultiKeyUpdate =
  | {
      action: 'enable_key' | 'disable_key' | 'delete_key'
      key_index: number
      key_id: string
    }
  | { action: 'enable_all_keys' | 'disable_all_keys' | 'delete_disabled_keys' }
  | ({ action: 'configure_routing' } & MultiKeyRouting)
  | {
      action: 'configure_keys'
      key_ids: string[]
      operation_id: string
      remark?: string
      balance_enabled?: boolean
      balance_usd?: string
      expected_balance_usd?: string
      discount?: number
      max_concurrency?: number
    }
  | {
      action: 'recharge_keys'
      key_ids: string[]
      operation_id: string
      amount_usd: string
      note: string
    }

export interface MultiKeyChange {
  request: MultiKeyUpdate
  description: string
  destructive?: boolean
  onSuccess?: () => void
}

export interface BatchDeleteParams {
  ids: number[]
}

export interface BatchSetTagParams {
  ids: number[]
  tag: string | null
}

export interface TagOperationParams {
  tag: string
  new_tag?: string
  priority?: number
  cost_discount?: number | null
  invoice_vat_rate?: number | null
  weight?: number
  rpm?: number
  tpm?: number
  model_mapping?: string
  models?: string
  groups?: string
}

// ============================================================================
// Form Data Types
// ============================================================================

export interface ChannelFormData {
  name: string
  type: number
  base_url: string
  key: string
  openai_organization?: string
  models: string
  group: string
  model_mapping?: string
  priority?: number
  weight?: number
  rpm?: number
  tpm?: number
  test_model?: string
  auto_ban?: number
  monitor_config?: string
  status: number
  status_code_mapping?: string
  tag?: string
  remark?: string
  setting?: string
  param_override?: string
  header_override?: string
  settings?: string
  other?: string
  // Multi-key specific
  multi_key_mode?: 'single' | 'batch' | 'multi_to_single'
  multi_key_type?: 'random' | 'polling'
  batch_add_set_key_prefix_2_name?: boolean
}

// ============================================================================
// Add Channel Request (special structure)
// ============================================================================

export interface AddChannelRequest {
  mode: 'single' | 'batch' | 'multi_to_single'
  multi_key_mode?: 'random' | 'polling'
  batch_add_set_key_prefix_2_name?: boolean
  channel: Partial<Channel>
}
