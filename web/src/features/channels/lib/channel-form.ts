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

import {
  CLAUDE_FIELD_PASSTHROUGH_TYPES,
  CHANNEL_TYPE_NEW_API,
  CHANNEL_TYPE_OLLAMA,
  CHANNEL_TYPE_TASK_PLUGIN,
  CHANNEL_TYPE_VLLM,
  CHANNEL_TYPE_SGLANG,
  CHANNEL_STATUS,
  ERROR_MESSAGES,
  FIELD_PASSTHROUGH_TYPES,
  MODEL_FETCHABLE_TYPES,
  OPENAI_FIELD_PASSTHROUGH_TYPES,
} from '../constants'
import type { Channel } from '../types'
import {
  CHANNEL_TYPE_ADVANCED_CUSTOM,
  advancedCustomConfigUsesRelativeUpstreamPath,
  hasValidAdvancedCustomModelListRoute,
  parseAdvancedCustomConfig,
  stringifyAdvancedCustomConfig,
  validateAdvancedCustomConfig,
} from './advanced-custom'
import { readTaskExtendPluginKeys } from './channel-plugin-extensions'
import { supportsResponsesWebSocket } from './responses-websocket'

// ============================================================================
// Form Validation Schema
// ============================================================================

const SUPPORTED_PROXY_PROTOCOLS = new Set([
  'http:',
  'https:',
  'socks5:',
  'socks5h:',
])

const GATEWAY_MANAGED_STREAM_HEADERS = new Set([
  'connection',
  'keep-alive',
  'proxy-authenticate',
  'proxy-authorization',
  'te',
  'trailer',
  'transfer-encoding',
  'upgrade',
  'content-length',
  'content-encoding',
  'content-type',
  'cache-control',
  'x-accel-buffering',
  'authorization',
  'cookie',
  'set-cookie',
])

function parseStreamResponseHeaders(value: string | undefined): string[] {
  const names = new Map<string, string>()
  for (const line of value?.split('\n') ?? []) {
    const name = line.trim()
    if (name && !names.has(name.toLowerCase())) {
      names.set(name.toLowerCase(), name)
    }
  }
  return [...names.values()]
}

function isOptionalProxyURL(value: string | undefined): boolean {
  const trimmedValue = value?.trim() || ''
  if (!trimmedValue) return true

  const schemeSeparatorIndex = trimmedValue.indexOf('://')
  if (schemeSeparatorIndex <= 0) return false

  const authorityAndSuffix = trimmedValue.slice(schemeSeparatorIndex + 3)
  const suffixIndex = authorityAndSuffix.search(/[/?#]/)
  if (suffixIndex >= 0 && authorityAndSuffix.slice(suffixIndex) !== '/') {
    return false
  }

  try {
    const parsedURL = new URL(trimmedValue)
    return (
      SUPPORTED_PROXY_PROTOCOLS.has(parsedURL.protocol) &&
      Boolean(parsedURL.hostname) &&
      parsedURL.port !== '0'
    )
  } catch {
    return false
  }
}

function isRelativeAPIPath(value: string | undefined): boolean {
  const path = value?.trim() || ''
  return path.startsWith('/') && !path.startsWith('//') && !path.includes('://')
}

export const HTTP_PROTOCOL_AUTO = 'auto'
export const HTTP_PROTOCOL_HTTP1 = 'http1'
export const MAX_HTTP2_CONNECTION_SHARDS = 8

export function normalizeHttpProtocol(
  value: string | undefined | null
): 'auto' | 'http1' {
  const normalized = String(value || '')
    .trim()
    .toLowerCase()
  if (normalized === HTTP_PROTOCOL_HTTP1) {
    return HTTP_PROTOCOL_HTTP1
  }
  return HTTP_PROTOCOL_AUTO
}

export function normalizeHttp2ConnectionShards(
  value: number | undefined | null
): number {
  if (value == null || Number.isNaN(value) || value === 0) {
    return 1
  }
  if (value < 1) {
    return 1
  }
  if (value > MAX_HTTP2_CONNECTION_SHARDS) {
    return MAX_HTTP2_CONNECTION_SHARDS
  }
  return value
}

function parseOptionalJson(value: string | undefined): unknown {
  if (!value?.trim()) return undefined
  return JSON.parse(value)
}

function isJsonObjectValue(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function isOptionalJsonObject(value: string | undefined): boolean {
  try {
    const parsed = parseOptionalJson(value)
    return parsed === undefined || isJsonObjectValue(parsed)
  } catch {
    return false
  }
}

function isValidHeaderValue(value: string): boolean {
  for (const char of value) {
    const code = char.charCodeAt(0)
    if ((code < 32 && code !== 9) || code === 127) return false
  }
  return true
}

function isOptionalRequestHeaderOverride(value: string | undefined): boolean {
  if (!isOptionalJsonObject(value)) return false
  const names = new Set<string>()
  const validName = /^[!#$%&'*+.^_`|~0-9A-Za-z-]+$/
  for (const [raw, header] of Object.entries(parseOptionalJson(value) ?? {})) {
    const key = raw.trim()
    const regex = /^(?:re|regex):(.*)$/i.exec(key)
    const name = regex ? `re:${regex[1].trim()}` : key.toLowerCase()
    if (names.has(name) || name === 're:') return false
    names.add(name)
    if (name === '*' || regex) continue
    if (
      !validName.test(name) ||
      typeof header !== 'string' ||
      !isValidHeaderValue(header)
    ) {
      return false
    }
    const template = header.trim()
    if (
      template.startsWith('{client_header:') &&
      (!template.endsWith('}') ||
        !validName.test(template.slice('{client_header:'.length, -1).trim()))
    ) {
      return false
    }
  }
  return true
}

function isResponseOverrideHeaderName(name: string): boolean {
  const key = name.toLowerCase()
  return (
    /^[!#$%&'*+.^_`|~0-9A-Za-z-]{1,128}$/.test(name) &&
    key !== '*' &&
    key !== 'x-oneapi-request-id' &&
    !GATEWAY_MANAGED_STREAM_HEADERS.has(key)
  )
}

function isOptionalResponseHeaderOverride(value: string | undefined): boolean {
  if (!isOptionalJsonObject(value)) return false
  const entries = Object.entries(parseOptionalJson(value) ?? {})
  const names = new Set<string>()
  if (entries.length > 64) return false
  for (const [name, header] of entries) {
    const key = name.toLowerCase()
    if (!isResponseOverrideHeaderName(name) || names.has(key)) return false
    names.add(key)
    if (header === null) continue
    if (typeof header === 'string') {
      if (!isValidHeaderValue(header)) return false
      continue
    }
    if (
      !isJsonObjectValue(header) ||
      Object.keys(header).length !== 1 ||
      typeof header.from_body !== 'string' ||
      !header.from_body.trim()
    ) {
      return false
    }
  }
  return true
}

export const RESPONSE_BODY_MODES = new Set([
  'set',
  'delete',
  'append',
  'prepend',
  'copy',
  'copy_from_header',
  'move',
  'replace',
  'regex_replace',
  'trim_prefix',
  'trim_suffix',
  'ensure_prefix',
  'ensure_suffix',
  'trim_space',
  'to_lower',
  'to_upper',
  'prune_objects',
])

function isOptionalResponseBodyOverride(value: string | undefined): boolean {
  if (!isOptionalJsonObject(value)) return false
  const body = parseOptionalJson(value)
  if (!isJsonObjectValue(body) || !('operations' in body)) return true
  return (
    Array.isArray(body.operations) &&
    body.operations.every((op: unknown) => {
      if (
        !isJsonObjectValue(op) ||
        typeof op.mode !== 'string' ||
        !RESPONSE_BODY_MODES.has(op.mode)
      ) {
        return false
      }
      if (op.mode === 'copy' || op.mode === 'move') {
        return (
          typeof op.from === 'string' &&
          op.from.trim() &&
          typeof op.to === 'string' &&
          op.to.trim()
        )
      }
      if (op.mode === 'copy_from_header') {
        return (
          typeof op.from === 'string' &&
          isResponseOverrideHeaderName(op.from.trim()) &&
          typeof op.path === 'string' &&
          op.path.trim() !== ''
        )
      }
      return (
        op.mode === 'prune_objects' ||
        (typeof op.path === 'string' && op.path.trim())
      )
    })
  )
}

function isOptionalModelMapping(value: string | undefined): boolean {
  try {
    const parsed = parseOptionalJson(value)
    if (parsed === undefined) return true
    if (!isJsonObjectValue(parsed)) return false
    return Object.values(parsed).every((item) => typeof item === 'string')
  } catch {
    return false
  }
}

function isOptionalStatusCodeMapping(value: string | undefined): boolean {
  try {
    const parsed = parseOptionalJson(value)
    if (parsed === undefined) return true
    if (!isJsonObjectValue(parsed)) return false
    return Object.entries(parsed).every(([from, to]) => {
      const fromCode = Number(from)
      const toCode = Number(to)
      return (
        Number.isInteger(fromCode) &&
        Number.isInteger(toCode) &&
        fromCode >= 100 &&
        fromCode <= 599 &&
        toCode >= 100 &&
        toCode <= 599
      )
    })
  } catch {
    return false
  }
}

function isCodexCredential(value: string | undefined): boolean {
  try {
    const parsed = parseOptionalJson(value)
    if (parsed === undefined) return true
    return (
      isJsonObjectValue(parsed) &&
      typeof parsed.access_token === 'string' &&
      parsed.access_token.trim().length > 0 &&
      typeof parsed.account_id === 'string' &&
      parsed.account_id.trim().length > 0
    )
  } catch {
    return false
  }
}

function isVertexJsonKey(value: string | undefined): boolean {
  try {
    const parsed = parseOptionalJson(value)
    if (parsed === undefined) return true
    if (Array.isArray(parsed)) {
      return parsed.every((item) => isJsonObjectValue(item))
    }
    return isJsonObjectValue(parsed)
  } catch {
    return false
  }
}

function addRequiredIssue(
  ctx: z.RefinementCtx,
  path: string,
  message: string
): void {
  ctx.addIssue({
    code: z.ZodIssueCode.custom,
    path: [path],
    message,
  })
}

export const channelFormSchema = z
  .object({
    name: z.string().min(1, ERROR_MESSAGES.REQUIRED_NAME),
    type: z.number().min(0, ERROR_MESSAGES.REQUIRED_TYPE),
    base_url: z.string().optional(),
    task_plugin_key: z.string().optional(),
    task_extend_plugin_keys: z.array(z.string()).optional(),
    key: z.string(),
    openai_organization: z.string().optional(),
    models: z.string().min(1, ERROR_MESSAGES.REQUIRED_MODELS),
    group: z
      .array(z.string())
      .min(1, ERROR_MESSAGES.REQUIRED_GROUP)
      .max(16, ERROR_MESSAGES.MAX_GROUPS),
    model_mapping: z
      .string()
      .optional()
      .refine(
        isOptionalModelMapping,
        'Model mapping must be a JSON object with string values'
      ),
    rpm: z.number().int().min(0).max(Number.MAX_SAFE_INTEGER).optional(),
    tpm: z.number().int().min(0).max(Number.MAX_SAFE_INTEGER).optional(),
    priority: z.number().optional(),
    cost_discount: z.number().min(0).max(1).nullable().optional(),
    invoice_vat_rate: z.number().min(0).max(100).nullable().optional(),
    weight: z.number().int().min(0).max(2_147_483_637).optional(),
    test_model: z.string().optional(),
    monitor_config: z.string().optional(),
    auto_ban: z.number().optional(),
    status: z.number(),
    status_code_mapping: z
      .string()
      .optional()
      .refine(
        isOptionalStatusCodeMapping,
        'Status code mapping must use valid HTTP status codes'
      ),
    tag: z.string().optional(),
    remark: z
      .string()
      .max(255, 'Remark must be less than 255 characters')
      .optional(),
    setting: z
      .string()
      .optional()
      .refine(isOptionalJsonObject, ERROR_MESSAGES.INVALID_JSON),
    param_override: z
      .string()
      .optional()
      .refine(isOptionalJsonObject, ERROR_MESSAGES.INVALID_JSON),
    parameter_capabilities: z
      .string()
      .optional()
      .refine(isOptionalJsonObject, ERROR_MESSAGES.INVALID_JSON),
    header_override: z
      .string()
      .optional()
      .refine(
        isOptionalRequestHeaderOverride,
        'Invalid request header override'
      ),
    response_header_override: z
      .string()
      .optional()
      .refine(
        isOptionalResponseHeaderOverride,
        'Use up to 64 unique, non-reserved header names with strings, null, or from_body references.'
      ),
    response_body_override: z
      .string()
      .optional()
      .refine(
        isOptionalResponseBodyOverride,
        'Enter a JSON object with valid response body rules.'
      ),
    settings: z
      .string()
      .optional()
      .refine(isOptionalJsonObject, ERROR_MESSAGES.INVALID_JSON),
    advanced_custom: z.string().optional(),
    other: z.string().optional(),
    // Multi-key options (not sent to backend directly)
    multi_key_mode: z.enum(['single', 'batch', 'multi_to_single']).optional(),
    multi_key_type: z.enum(['random', 'polling']).optional(),
    batch_add_set_key_prefix_2_name: z.boolean().optional(),
    key_mode: z.enum(['append', 'replace']).optional(), // For editing multi-key channels
    // Channel extra settings (stored in setting JSON, not sent directly)
    force_format: z.boolean().optional(),
    thinking_to_content: z.boolean().optional(),
    ollama_native_claude: z.boolean().optional(),
    proxy: z
      .string()
      .optional()
      .refine(isOptionalProxyURL, ERROR_MESSAGES.INVALID_PROXY),
    http_protocol: z.enum(['auto', 'http1']).optional(),
    http2_connection_shards: z.number().int().optional(),
    http1_large_body_enabled: z.boolean().optional(),
    http1_large_body_threshold_kib: z.number().optional(),
    tls_insecure_skip_verify: z.boolean().optional(),
    pass_through_body_enabled: z.boolean().optional(),
    responses_websocket_enabled: z.boolean().optional(),
    cache_write_simulation_enabled: z.boolean().optional(),
    cache_write_simulation_threshold: z
      .number()
      .int()
      .min(0)
      .max(2147483647)
      .optional(),
    cache_write_simulation_percentage: z.number().min(0).max(100).optional(),
    cache_write_simulation_ttl: z.enum(['5m', '1h']).optional(),
    stream_response_headers: z
      .string()
      .optional()
      .refine((value) => {
        const names = parseStreamResponseHeaders(value)
        return (
          names.length <= 64 &&
          names.every(
            (name) =>
              name.length <= 128 &&
              /^[!#$%&'*+.^_`|~0-9A-Za-z-]+$/.test(name) &&
              !GATEWAY_MANAGED_STREAM_HEADERS.has(name.toLowerCase())
          )
        )
      }, 'Enter up to 64 valid header names, at most 128 characters each. Gateway-managed headers cannot be forwarded.'),
    system_prompt: z.string().optional(),
    system_prompt_override: z.boolean().optional(),
    // Type-specific settings (stored in settings JSON)
    is_enterprise_account: z.boolean().optional(), // OpenRouter specific
    vertex_key_type: z.enum(['json', 'api_key']).optional(), // Vertex AI specific
    vertex_project_id: z.string().optional(), // Vertex AI specific (api_key mode only)
    vertex_api_version: z.enum(['v1', 'v1beta1']).optional(), // Vertex AI Google model (Gemini, Imagen) path version
    aws_key_type: z.enum(['ak_sk', 'api_key']).optional(), // AWS specific
    aws_api_type: z.enum(['invoke_model', 'mantle']).optional(),
    azure_responses_version: z.string().optional(), // Azure specific
    doubao_video_api_mode: z
      .enum(['v3', 'video_generations', 'custom'])
      .optional(),
    doubao_video_submit_path: z.string().optional(),
    doubao_video_fetch_path: z.string().optional(),
    // Field passthrough controls (stored in settings JSON)
    allow_service_tier: z.boolean().optional(), // OpenAI/Anthropic
    disable_store: z.boolean().optional(), // OpenAI only
    allow_safety_identifier: z.boolean().optional(), // OpenAI only
    allow_include_obfuscation: z.boolean().optional(), // OpenAI: include usage obfuscation
    allow_inference_geo: z.boolean().optional(), // OpenAI/Anthropic: inference geography
    allow_speed: z.boolean().optional(), // Anthropic: speed mode control
    claude_beta_query: z.boolean().optional(), // Anthropic: beta query passthrough
    ollama_openai_chat: z.boolean().optional(), // Ollama: OpenAI-compatible /v1/chat/completions instead of native /api/chat
    disable_task_polling_sleep: z.boolean().optional(),
    seedance_base64_video_to_url: z.boolean().optional(),
    // Upstream model update settings (stored in settings JSON)
    upstream_model_update_check_enabled: z.boolean().optional(),
    upstream_model_update_auto_sync_enabled: z.boolean().optional(),
    upstream_model_update_ignored_models: z.string().optional(),
  })
  .superRefine((data, ctx) => {
    if (data.cache_write_simulation_enabled) {
      if (data.cache_write_simulation_threshold === undefined) {
        addRequiredIssue(
          ctx,
          'cache_write_simulation_threshold',
          'Cache write input threshold is required'
        )
      }
      if (data.cache_write_simulation_percentage === undefined) {
        addRequiredIssue(
          ctx,
          'cache_write_simulation_percentage',
          'Cache write percentage is required'
        )
      }
    }
    if (
      [
        3,
        8,
        36,
        45,
        CHANNEL_TYPE_NEW_API,
        CHANNEL_TYPE_TASK_PLUGIN,
        CHANNEL_TYPE_VLLM,
        CHANNEL_TYPE_SGLANG,
      ].includes(data.type) &&
      !data.base_url?.trim()
    ) {
      addRequiredIssue(
        ctx,
        'base_url',
        'Base URL is required for this channel type'
      )
    }
    if (
      data.type === CHANNEL_TYPE_TASK_PLUGIN &&
      !data.task_plugin_key?.trim()
    ) {
      addRequiredIssue(ctx, 'task_plugin_key', 'Task plugin is required')
    }

    if (data.type === CHANNEL_TYPE_ADVANCED_CUSTOM) {
      const advancedCustomConfig = parseAdvancedCustomConfig(
        data.advanced_custom
      )
      const advancedCustomError =
        validateAdvancedCustomConfig(advancedCustomConfig)
      if (advancedCustomError) {
        addRequiredIssue(ctx, 'advanced_custom', advancedCustomError.message)
      }
      if (
        advancedCustomConfigUsesRelativeUpstreamPath(advancedCustomConfig) &&
        !data.base_url?.trim()
      ) {
        addRequiredIssue(
          ctx,
          'base_url',
          'Base URL is required when an advanced route uses an upstream path'
        )
      }
      if (
        data.upstream_model_update_check_enabled === true &&
        !hasValidAdvancedCustomModelListRoute(advancedCustomConfig)
      ) {
        addRequiredIssue(
          ctx,
          'upstream_model_update_check_enabled',
          'OpenAI Models route is required to enable upstream model checks'
        )
      }
    }

    if ([3, 18, 21, 39, 41, 49].includes(data.type) && !data.other?.trim()) {
      addRequiredIssue(
        ctx,
        'other',
        'This channel type requires additional configuration'
      )
    }

    if (data.type === 57) {
      if (data.multi_key_mode && data.multi_key_mode !== 'single') {
        addRequiredIssue(
          ctx,
          'multi_key_mode',
          'Codex channels do not support batch creation'
        )
      }
      if (data.key?.trim() && !isCodexCredential(data.key)) {
        addRequiredIssue(
          ctx,
          'key',
          'Codex credential must be a JSON object with access_token and account_id'
        )
      }
    }

    if (
      data.type === 41 &&
      data.vertex_key_type === 'json' &&
      data.key?.trim() &&
      !isVertexJsonKey(data.key)
    ) {
      addRequiredIssue(
        ctx,
        'key',
        'Vertex AI service account key must be valid JSON'
      )
    }

    if (
      data.type === 41 &&
      data.vertex_key_type === 'api_key' &&
      data.multi_key_mode &&
      data.multi_key_mode !== 'single'
    ) {
      addRequiredIssue(
        ctx,
        'multi_key_mode',
        'Vertex AI API Key mode does not support batch creation'
      )
    }

    if (data.type === 54 && data.doubao_video_api_mode === 'custom') {
      if (!isRelativeAPIPath(data.doubao_video_submit_path)) {
        addRequiredIssue(
          ctx,
          'doubao_video_submit_path',
          'Submit task path must be a relative path starting with /'
        )
      }
      if (
        !isRelativeAPIPath(data.doubao_video_fetch_path) ||
        !data.doubao_video_fetch_path?.includes('{id}')
      ) {
        addRequiredIssue(
          ctx,
          'doubao_video_fetch_path',
          'Query task path must be a relative path containing {id}'
        )
      }
    }

    const protocol = normalizeHttpProtocol(data.http_protocol)
    if (data.http1_large_body_enabled) {
      const threshold = data.http1_large_body_threshold_kib
      if (
        threshold == null ||
        !Number.isInteger(threshold) ||
        threshold < 1 ||
        threshold > 1048576
      ) {
        addRequiredIssue(
          ctx,
          'http1_large_body_threshold_kib',
          'Body size threshold must be an integer between 1 and 1048576 KiB'
        )
      }
      if (protocol === HTTP_PROTOCOL_HTTP1) {
        addRequiredIssue(
          ctx,
          'http1_large_body_enabled',
          'Large-body routing requires automatic HTTP protocol selection'
        )
      }
    }
    const shards = data.http2_connection_shards ?? 1
    if (shards < 1 || shards > MAX_HTTP2_CONNECTION_SHARDS) {
      addRequiredIssue(
        ctx,
        'http2_connection_shards',
        ERROR_MESSAGES.INVALID_HTTP2_CONNECTION_SHARDS
      )
    }
    if (protocol === HTTP_PROTOCOL_HTTP1 && shards > 1) {
      addRequiredIssue(
        ctx,
        'http2_connection_shards',
        ERROR_MESSAGES.INVALID_HTTP1_WITH_SHARDS
      )
    }
  })

export type ChannelFormValues = z.infer<typeof channelFormSchema>

// ============================================================================
// Default Form Values
// ============================================================================

export const CHANNEL_FORM_DEFAULT_VALUES: ChannelFormValues = {
  name: '',
  type: 1,
  base_url: '',
  task_plugin_key: '',
  task_extend_plugin_keys: [],
  key: '',
  openai_organization: '',
  models: '',
  group: ['default'],
  model_mapping: '',
  rpm: 0,
  tpm: 0,
  priority: 0,
  cost_discount: null,
  invoice_vat_rate: null,
  weight: 0,
  test_model: '',
  monitor_config: '',
  auto_ban: 1,
  status: CHANNEL_STATUS.ENABLED,
  status_code_mapping: '',
  tag: '',
  remark: '',
  setting: '',
  param_override: '',
  parameter_capabilities: '',
  header_override: '',
  settings: '{}',
  other: '',
  multi_key_mode: 'single',
  multi_key_type: 'random',
  batch_add_set_key_prefix_2_name: false,
  key_mode: 'append',
  // Channel extra settings
  force_format: false,
  thinking_to_content: false,
  ollama_native_claude: false,
  proxy: '',
  http_protocol: HTTP_PROTOCOL_AUTO,
  http2_connection_shards: 1,
  http1_large_body_enabled: false,
  http1_large_body_threshold_kib: 1024,
  tls_insecure_skip_verify: false,
  pass_through_body_enabled: false,
  responses_websocket_enabled: false,
  cache_write_simulation_enabled: false,
  cache_write_simulation_threshold: 1024,
  cache_write_simulation_percentage: 100,
  cache_write_simulation_ttl: '5m',
  stream_response_headers: '',
  response_header_override: '',
  response_body_override: '',
  system_prompt: '',
  system_prompt_override: false,
  // Type-specific settings
  is_enterprise_account: false,
  vertex_key_type: 'json',
  vertex_project_id: '',
  vertex_api_version: 'v1',
  aws_key_type: 'ak_sk',
  aws_api_type: 'invoke_model',
  azure_responses_version: '',
  doubao_video_api_mode: 'v3',
  doubao_video_submit_path: '',
  doubao_video_fetch_path: '',
  // Field passthrough controls
  allow_service_tier: false,
  disable_store: false,
  allow_safety_identifier: false,
  allow_include_obfuscation: false,
  allow_inference_geo: false,
  allow_speed: false,
  claude_beta_query: false,
  ollama_openai_chat: false,
  disable_task_polling_sleep: false,
  seedance_base64_video_to_url: true,
  upstream_model_update_check_enabled: false,
  upstream_model_update_auto_sync_enabled: false,
  upstream_model_update_ignored_models: '',
  advanced_custom: '',
}

// ============================================================================
// Transform Functions
// ============================================================================

/**
 * Transform Channel from API to Form default values
 */
export function transformChannelToFormDefaults(
  channel: Channel
): ChannelFormValues {
  // Parse channel extra settings from setting field
  let extraSettings = {
    task_plugin_key: '',
    task_extend_plugin_keys: [] as string[],
    force_format: false,
    thinking_to_content: false,
    ollama_native_claude: false,
    proxy: '',
    http_protocol: HTTP_PROTOCOL_AUTO as 'auto' | 'http1',
    http2_connection_shards: 1,
    http1_large_body_enabled: false,
    http1_large_body_threshold_kib: 1024,
    tls_insecure_skip_verify: false,
    pass_through_body_enabled: false,
    responses_websocket_enabled: false,
    stream_response_headers: '',
    response_header_override: '',
    response_body_override: '',
    system_prompt: '',
    system_prompt_override: false,
  }

  if (channel.setting) {
    try {
      const parsed = JSON.parse(channel.setting)
      const protocol = normalizeHttpProtocol(parsed.http_protocol)
      const shards = normalizeHttp2ConnectionShards(
        parsed.http2_connection_shards
      )
      extraSettings = {
        task_plugin_key: parsed.task_plugin_key || '',
        task_extend_plugin_keys: readTaskExtendPluginKeys(channel.type, parsed),
        force_format: parsed.force_format || false,
        thinking_to_content: parsed.thinking_to_content || false,
        ollama_native_claude: parsed.ollama_native_claude === true,
        proxy: parsed.proxy || '',
        http_protocol: protocol,
        http2_connection_shards: protocol === HTTP_PROTOCOL_HTTP1 ? 1 : shards,
        http1_large_body_enabled:
          parsed.http1_large_body_enabled === true &&
          protocol !== HTTP_PROTOCOL_HTTP1,
        http1_large_body_threshold_kib:
          parsed.http1_large_body_threshold_bytes > 0
            ? parsed.http1_large_body_threshold_bytes / 1024
            : 1024,
        tls_insecure_skip_verify: parsed.tls_insecure_skip_verify === true,
        pass_through_body_enabled: parsed.pass_through_body_enabled || false,
        responses_websocket_enabled:
          parsed.responses_websocket_enabled === true,
        response_header_override: parsed.response_header_override
          ? JSON.stringify(parsed.response_header_override, null, 2)
          : '',
        response_body_override: parsed.response_body_override
          ? JSON.stringify(parsed.response_body_override, null, 2)
          : '',
        stream_response_headers: Array.isArray(parsed.stream_response_headers)
          ? parsed.stream_response_headers
              .filter((name: unknown) => typeof name === 'string')
              .join('\n')
          : '',
        system_prompt: parsed.system_prompt || '',
        system_prompt_override: parsed.system_prompt_override || false,
      }
    } catch (error) {
      // eslint-disable-next-line no-console
      console.error('Failed to parse channel setting:', error)
    }
  }

  // Parse type-specific settings from settings field
  let vertexKeyType: 'json' | 'api_key' = 'json'
  let vertexProjectId = ''
  let vertexApiVersion: 'v1' | 'v1beta1' = 'v1'
  let azureResponsesVersion = ''
  let isEnterpriseAccount = false
  let awsKeyType: 'ak_sk' | 'api_key' = 'ak_sk'
  let doubaoVideoAPIMode: 'v3' | 'video_generations' | 'custom' = 'v3'
  let doubaoVideoSubmitPath = ''
  let doubaoVideoFetchPath = ''
  let awsApiType: 'invoke_model' | 'mantle' = 'invoke_model'
  let allowServiceTier = false
  let disableStore = false
  let allowSafetyIdentifier = false
  let allowIncludeObfuscation = false
  let allowInferenceGeo = false
  let allowSpeed = false
  let claudeBetaQuery = false
  let ollamaOpenAIChat = false
  let disableTaskPollingSleep = false
  let seedanceBase64VideoToURL = true
  let upstreamModelUpdateCheckEnabled = false
  let upstreamModelUpdateAutoSyncEnabled = false
  let upstreamModelUpdateIgnoredModels = ''
  let advancedCustom = ''
  let parameterCapabilities = ''
  let cacheWriteSimulation = {
    cache_write_simulation_enabled: false,
    cache_write_simulation_threshold: 1024,
    cache_write_simulation_percentage: 100,
    cache_write_simulation_ttl: '5m' as '5m' | '1h',
  }

  if (channel.settings) {
    try {
      const parsed = JSON.parse(channel.settings)
      if (parsed.cache_write_simulation) {
        const policy = parsed.cache_write_simulation
        cacheWriteSimulation = {
          cache_write_simulation_enabled: policy.enabled === true,
          cache_write_simulation_threshold: policy.min_input_tokens ?? 1024,
          cache_write_simulation_percentage: policy.percentage ?? 100,
          cache_write_simulation_ttl: policy.ttl === '1h' ? '1h' : '5m',
        }
      }
      vertexKeyType = parsed.vertex_key_type || 'json'
      vertexProjectId = parsed.vertex_project_id || ''
      vertexApiVersion =
        parsed.vertex_api_version === 'v1beta1' ? 'v1beta1' : 'v1'
      azureResponsesVersion = parsed.azure_responses_version || ''
      isEnterpriseAccount = parsed.openrouter_enterprise === true
      awsKeyType = parsed.aws_key_type || 'ak_sk'
      if (
        ['v3', 'video_generations', 'custom'].includes(
          parsed.doubao_video_api_mode
        )
      ) {
        doubaoVideoAPIMode = parsed.doubao_video_api_mode
      }
      doubaoVideoSubmitPath = parsed.doubao_video_submit_path || ''
      doubaoVideoFetchPath = parsed.doubao_video_fetch_path || ''
      awsApiType = parsed.aws_api_type || 'invoke_model'
      allowServiceTier = parsed.allow_service_tier === true
      disableStore = parsed.disable_store === true
      allowSafetyIdentifier = parsed.allow_safety_identifier === true
      allowIncludeObfuscation = parsed.allow_include_obfuscation === true
      allowInferenceGeo = parsed.allow_inference_geo === true
      allowSpeed = parsed.allow_speed === true
      claudeBetaQuery = parsed.claude_beta_query === true
      ollamaOpenAIChat = parsed.ollama_openai_chat === true
      disableTaskPollingSleep = parsed.disable_task_polling_sleep === true
      seedanceBase64VideoToURL = parsed.seedance_base64_video_to_url !== false
      upstreamModelUpdateCheckEnabled =
        parsed.upstream_model_update_check_enabled === true
      upstreamModelUpdateAutoSyncEnabled =
        parsed.upstream_model_update_auto_sync_enabled === true
      upstreamModelUpdateIgnoredModels = Array.isArray(
        parsed.upstream_model_update_ignored_models
      )
        ? parsed.upstream_model_update_ignored_models.join(',')
        : ''
      if (parsed.advanced_custom) {
        advancedCustom = stringifyAdvancedCustomConfig(parsed.advanced_custom)
      }
      if (parsed.parameter_capabilities) {
        parameterCapabilities = JSON.stringify(
          parsed.parameter_capabilities,
          null,
          2
        )
      }
    } catch (error) {
      // eslint-disable-next-line no-console
      console.error('Failed to parse channel settings:', error)
    }
  }

  return {
    name: channel.name || '',
    type: channel.type,
    base_url: channel.base_url || '',
    key: '', // Never populate key from backend for security
    openai_organization: channel.openai_organization || '',
    models: channel.models || '',
    group: parseGroups(channel.group || 'default'),
    model_mapping: channel.model_mapping || '',
    rpm: channel.rpm ?? 0,
    tpm: channel.tpm ?? 0,
    priority: channel.priority || 0,
    cost_discount: channel.cost_discount ?? null,
    invoice_vat_rate:
      channel.invoice_vat_rate == null ? null : channel.invoice_vat_rate * 100,
    weight: channel.weight || 0,
    test_model: channel.test_model || '',
    monitor_config: channel.monitor_config || '',
    auto_ban: channel.auto_ban ?? 1,
    status: channel.status,
    status_code_mapping: channel.status_code_mapping || '',
    tag: channel.tag || '',
    remark: channel.remark || '',
    setting: channel.setting || '',
    param_override: channel.param_override || '',
    parameter_capabilities: parameterCapabilities,
    ...cacheWriteSimulation,
    header_override: channel.header_override || '',
    settings: channel.settings || '{}',
    other: channel.other || '',
    multi_key_mode: 'single',
    multi_key_type: channel.channel_info.multi_key_mode || 'random',
    batch_add_set_key_prefix_2_name: false,
    key_mode: 'append', // Default to append mode for editing multi-key channels
    // Channel extra settings
    ...extraSettings,
    // Type-specific settings
    is_enterprise_account: isEnterpriseAccount,
    vertex_key_type: vertexKeyType,
    vertex_project_id: vertexProjectId,
    vertex_api_version: vertexApiVersion,
    azure_responses_version: azureResponsesVersion,
    aws_key_type: awsKeyType,
    doubao_video_api_mode: doubaoVideoAPIMode,
    doubao_video_submit_path: doubaoVideoSubmitPath,
    doubao_video_fetch_path: doubaoVideoFetchPath,
    aws_api_type: awsApiType,
    allow_service_tier: allowServiceTier,
    disable_store: disableStore,
    allow_include_obfuscation: allowIncludeObfuscation,
    allow_inference_geo: allowInferenceGeo,
    allow_speed: allowSpeed,
    claude_beta_query: claudeBetaQuery,
    ollama_openai_chat: ollamaOpenAIChat,
    disable_task_polling_sleep: disableTaskPollingSleep,
    seedance_base64_video_to_url: seedanceBase64VideoToURL,
    allow_safety_identifier: allowSafetyIdentifier,
    upstream_model_update_check_enabled: upstreamModelUpdateCheckEnabled,
    upstream_model_update_auto_sync_enabled: upstreamModelUpdateAutoSyncEnabled,
    upstream_model_update_ignored_models: upstreamModelUpdateIgnoredModels,
    advanced_custom: advancedCustom,
  }
}

/**
 * Build the setting JSON string from form extra settings
 */
export function buildSettingJSON(formData: ChannelFormValues): string {
  const settingObj: Record<string, unknown> = {
    task_plugin_key:
      formData.type === CHANNEL_TYPE_TASK_PLUGIN
        ? formData.task_plugin_key?.trim() || ''
        : undefined,
    task_extend_plugin_keys:
      formData.type === CHANNEL_TYPE_NEW_API &&
      formData.task_extend_plugin_keys?.length
        ? formData.task_extend_plugin_keys
        : undefined,
    force_format: formData.force_format || false,
    thinking_to_content: formData.thinking_to_content || false,
    ollama_native_claude:
      formData.type === 4 && formData.ollama_native_claude ? true : undefined,
    proxy: formData.proxy?.trim() || '',
    pass_through_body_enabled: formData.pass_through_body_enabled === true,
    responses_websocket_enabled:
      supportsResponsesWebSocket(formData.type) &&
      formData.responses_websocket_enabled === true,
    response_header_override: parseOptionalJson(
      formData.response_header_override
    ),
    response_body_override: parseOptionalJson(formData.response_body_override),
    stream_response_headers: formData.stream_response_headers?.trim()
      ? parseStreamResponseHeaders(formData.stream_response_headers)
      : undefined,
    system_prompt: formData.system_prompt || '',
    system_prompt_override: formData.system_prompt_override || false,
  }

  const protocol = normalizeHttpProtocol(formData.http_protocol)
  const shards =
    protocol === HTTP_PROTOCOL_HTTP1
      ? 1
      : normalizeHttp2ConnectionShards(formData.http2_connection_shards)

  // Omit defaults so unchanged channels keep equivalent JSON.
  if (protocol === HTTP_PROTOCOL_HTTP1) {
    settingObj.http_protocol = HTTP_PROTOCOL_HTTP1
  } else if (shards > 1) {
    settingObj.http2_connection_shards = shards
  }
  if (formData.tls_insecure_skip_verify === true) {
    settingObj.tls_insecure_skip_verify = true
  }

  if (protocol !== HTTP_PROTOCOL_HTTP1 && formData.http1_large_body_enabled) {
    settingObj.http1_large_body_enabled = true
    settingObj.http1_large_body_threshold_bytes =
      (formData.http1_large_body_threshold_kib ?? 1024) * 1024
  }

  return JSON.stringify(settingObj)
}

/**
 * Build the settings JSON string (for type-specific config like vertex_key_type)
 */
function buildSettingsJSON(formData: ChannelFormValues): string {
  let settingsObj: Record<string, unknown> = {}

  // Try to parse existing settings first
  if (formData.settings && formData.settings !== '{}') {
    try {
      settingsObj = JSON.parse(formData.settings)
    } catch (error) {
      // eslint-disable-next-line no-console
      console.error('Failed to parse existing settings:', error)
    }
  }

  // Add vertex_key_type for Vertex AI channels (type 41)
  if (formData.type === 41) {
    settingsObj.vertex_key_type = formData.vertex_key_type || 'json'
    const vertexProjectId = formData.vertex_project_id?.trim()
    if (settingsObj.vertex_key_type === 'api_key' && vertexProjectId) {
      settingsObj.vertex_project_id = vertexProjectId
    } else {
      delete settingsObj.vertex_project_id
    }
    settingsObj.vertex_api_version = formData.vertex_api_version || 'v1'
  } else {
    delete settingsObj.vertex_key_type
    delete settingsObj.vertex_project_id
    delete settingsObj.vertex_api_version
  }

  // Add azure_responses_version for Azure channels (type 3)
  if (formData.type === 3 && formData.azure_responses_version) {
    settingsObj.azure_responses_version = formData.azure_responses_version
  } else if ('azure_responses_version' in settingsObj) {
    delete settingsObj.azure_responses_version
  }

  // Add enterprise account setting for OpenRouter (type 20)
  if (formData.type === 20) {
    settingsObj.openrouter_enterprise = formData.is_enterprise_account === true
  } else if ('openrouter_enterprise' in settingsObj) {
    delete settingsObj.openrouter_enterprise
  }

  // AWS interface selection is opt-in; existing channels retain InvokeModel.
  if (formData.type === 33) {
    settingsObj.aws_key_type = formData.aws_key_type || 'ak_sk'
    settingsObj.aws_api_type = formData.aws_api_type || 'invoke_model'
  } else {
    delete settingsObj.aws_key_type
    delete settingsObj.aws_api_type
  }

  if (formData.type === 54) {
    settingsObj.doubao_video_api_mode = formData.doubao_video_api_mode || 'v3'
    if (settingsObj.doubao_video_api_mode === 'custom') {
      settingsObj.doubao_video_submit_path =
        formData.doubao_video_submit_path?.trim() || ''
      settingsObj.doubao_video_fetch_path =
        formData.doubao_video_fetch_path?.trim() || ''
    } else {
      delete settingsObj.doubao_video_submit_path
      delete settingsObj.doubao_video_fetch_path
    }
  } else {
    delete settingsObj.doubao_video_api_mode
    delete settingsObj.doubao_video_submit_path
    delete settingsObj.doubao_video_fetch_path
  }

  if (
    formData.type === 54 ||
    formData.type === 104 ||
    (formData.type === 60 &&
      formData.task_extend_plugin_keys?.some(
        (key) => key === 'doubao' || key === 'seedance-sls'
      )) ||
    formData.task_plugin_key === 'doubao' ||
    formData.task_plugin_key === 'seedance-sls'
  ) {
    if (formData.seedance_base64_video_to_url === false) {
      settingsObj.seedance_base64_video_to_url = false
    } else {
      delete settingsObj.seedance_base64_video_to_url
    }
  } else {
    delete settingsObj.seedance_base64_video_to_url
  }

  // Field passthrough controls:
  // - OpenAI, Anthropic, Codex, and New API: allow_service_tier
  // - OpenAI request fields: OpenAI, Codex, and New API
  // - Claude request fields: Anthropic and New API
  if (FIELD_PASSTHROUGH_TYPES.has(formData.type)) {
    settingsObj.allow_service_tier = formData.allow_service_tier === true
  } else if ('allow_service_tier' in settingsObj) {
    delete settingsObj.allow_service_tier
  }

  if (OPENAI_FIELD_PASSTHROUGH_TYPES.has(formData.type)) {
    settingsObj.disable_store = formData.disable_store === true
    settingsObj.allow_safety_identifier =
      formData.allow_safety_identifier === true
    settingsObj.allow_include_obfuscation =
      formData.allow_include_obfuscation === true
  } else {
    if ('disable_store' in settingsObj) {
      delete settingsObj.disable_store
    }
    if ('allow_safety_identifier' in settingsObj) {
      delete settingsObj.allow_safety_identifier
    }
    if ('allow_include_obfuscation' in settingsObj) {
      delete settingsObj.allow_include_obfuscation
    }
  }

  if (
    OPENAI_FIELD_PASSTHROUGH_TYPES.has(formData.type) ||
    CLAUDE_FIELD_PASSTHROUGH_TYPES.has(formData.type)
  ) {
    settingsObj.allow_inference_geo = formData.allow_inference_geo === true
  } else if ('allow_inference_geo' in settingsObj) {
    delete settingsObj.allow_inference_geo
  }

  if (CLAUDE_FIELD_PASSTHROUGH_TYPES.has(formData.type)) {
    settingsObj.allow_speed = formData.allow_speed === true
  } else if ('allow_speed' in settingsObj) {
    delete settingsObj.allow_speed
  }

  // Only the Anthropic adaptor supports forcing the Claude beta query.
  if (formData.type === 14) {
    settingsObj.claude_beta_query = formData.claude_beta_query === true
  } else if ('claude_beta_query' in settingsObj) {
    delete settingsObj.claude_beta_query
  }

  // Only the Ollama adaptor can switch chat completions to the OpenAI-compatible endpoint.
  if (formData.type === CHANNEL_TYPE_OLLAMA) {
    settingsObj.ollama_openai_chat = formData.ollama_openai_chat === true
  } else if ('ollama_openai_chat' in settingsObj) {
    delete settingsObj.ollama_openai_chat
  }

  settingsObj.disable_task_polling_sleep =
    formData.disable_task_polling_sleep === true

  // Upstream model update settings (for model-fetchable channel types)
  if (MODEL_FETCHABLE_TYPES.has(formData.type)) {
    settingsObj.upstream_model_update_check_enabled =
      formData.upstream_model_update_check_enabled === true
    settingsObj.upstream_model_update_auto_sync_enabled =
      settingsObj.upstream_model_update_check_enabled === true &&
      formData.upstream_model_update_auto_sync_enabled === true
    settingsObj.upstream_model_update_ignored_models = [
      ...new Set(
        String(formData.upstream_model_update_ignored_models || '')
          .split(',')
          .map((model) => model.trim())
          .filter(Boolean)
      ),
    ]
    if (
      !Array.isArray(settingsObj.upstream_model_update_last_detected_models) ||
      settingsObj.upstream_model_update_check_enabled !== true
    ) {
      settingsObj.upstream_model_update_last_detected_models = []
    }
    if (typeof settingsObj.upstream_model_update_last_check_time !== 'number') {
      settingsObj.upstream_model_update_last_check_time = 0
    }
  }

  if (formData.type === CHANNEL_TYPE_ADVANCED_CUSTOM) {
    const advancedCustomConfig = parseAdvancedCustomConfig(
      formData.advanced_custom
    )
    if (advancedCustomConfig) {
      settingsObj.advanced_custom = advancedCustomConfig
    }
  } else if ('advanced_custom' in settingsObj) {
    delete settingsObj.advanced_custom
  }

  if (formData.parameter_capabilities?.trim()) {
    settingsObj.parameter_capabilities = JSON.parse(
      formData.parameter_capabilities
    )
  } else if ('parameter_capabilities' in settingsObj) {
    delete settingsObj.parameter_capabilities
  }
  delete settingsObj.video_capabilities

  if (formData.cache_write_simulation_enabled) {
    settingsObj.cache_write_simulation = {
      enabled: true,
      min_input_tokens: formData.cache_write_simulation_threshold ?? 1024,
      percentage: formData.cache_write_simulation_percentage ?? 100,
      ttl: formData.cache_write_simulation_ttl ?? '5m',
    }
  } else {
    delete settingsObj.cache_write_simulation
  }

  return JSON.stringify(settingsObj)
}

function normalizeBaseUrl(value: string | undefined): string {
  return String(value || '')
    .trim()
    .replace(/\/+$/, '')
}

/**
 * Transform form data to API payload for creating channel
 */
export function transformFormDataToCreatePayload(formData: ChannelFormValues): {
  mode: 'single' | 'batch' | 'multi_to_single'
  multi_key_mode?: 'random' | 'polling'
  batch_add_set_key_prefix_2_name?: boolean
  channel: Partial<Channel>
} {
  const mode = formData.multi_key_mode || 'single'

  const channel: Partial<Channel> = {
    name: formData.name,
    type: formData.type,
    base_url: normalizeBaseUrl(formData.base_url) || null,
    key: formData.key,
    openai_organization: formData.openai_organization || null,
    models: formData.models,
    group: formatGroups(formData.group),
    model_mapping: formData.model_mapping || null,
    rpm: formData.rpm ?? 0,
    tpm: formData.tpm ?? 0,
    priority: formData.priority ?? null,
    cost_discount: formData.cost_discount ?? null,
    invoice_vat_rate:
      formData.invoice_vat_rate == null
        ? null
        : formData.invoice_vat_rate / 100,
    weight: formData.weight ?? null,
    test_model: formData.test_model || null,
    monitor_config: formData.monitor_config || '{}',
    auto_ban: formData.auto_ban ?? 1,
    status: formData.status,
    status_code_mapping: formData.status_code_mapping || null,
    tag: formData.tag || null,
    remark: formData.remark || '',
    setting: buildSettingJSON(formData),
    param_override: formData.param_override || null,
    header_override: formData.header_override || null,
    settings: buildSettingsJSON(formData),
    other: formData.other || '',
  }

  // Clean up empty strings to null for optional fields
  Object.keys(channel).forEach((key) => {
    if (channel[key as keyof typeof channel] === '') {
      ;(channel as Record<string, unknown>)[key] = null
    }
  })

  return {
    mode,
    multi_key_mode:
      mode === 'multi_to_single' ? formData.multi_key_type : undefined,
    batch_add_set_key_prefix_2_name:
      mode === 'batch' ? formData.batch_add_set_key_prefix_2_name : undefined,
    channel,
  }
}

/**
 * Transform form data to API payload for updating channel
 */
export function transformFormDataToUpdatePayload(
  formData: ChannelFormValues,
  channelId: number
): Partial<Channel> {
  const payload: Partial<Channel> = {
    id: channelId,
    name: formData.name,
    type: formData.type,
    base_url: normalizeBaseUrl(formData.base_url) || null,
    openai_organization: formData.openai_organization || null,
    models: formData.models,
    group: formatGroups(formData.group),
    model_mapping: formData.model_mapping || null,
    rpm: formData.rpm ?? 0,
    tpm: formData.tpm ?? 0,
    priority: formData.priority ?? 0,
    cost_discount: formData.cost_discount ?? null,
    invoice_vat_rate:
      formData.invoice_vat_rate == null
        ? null
        : formData.invoice_vat_rate / 100,
    weight: formData.weight ?? 0,
    test_model: formData.test_model || null,
    monitor_config: formData.monitor_config || '{}',
    auto_ban: formData.auto_ban ?? 1,
    status_code_mapping: formData.status_code_mapping || null,
    tag: formData.tag || null,
    remark: formData.remark || '',
    setting: buildSettingJSON(formData),
    param_override: formData.param_override || null,
    header_override: formData.header_override || null,
    settings: buildSettingsJSON(formData),
    other: formData.other || '',
  }

  // Only include key if it was changed (not empty)
  if (formData.key && formData.key.trim()) {
    payload.key = formData.key
  }

  // Clean up empty strings to null for optional fields
  Object.keys(payload).forEach((key) => {
    if (payload[key as keyof typeof payload] === '') {
      ;(payload as Record<string, unknown>)[key] = null
    }
  })

  // Send explicit empty strings for nullable fields so GORM updates can clear them.
  payload.base_url = normalizeBaseUrl(formData.base_url) || ''
  payload.openai_organization = formData.openai_organization || ''
  payload.test_model = formData.test_model || ''
  payload.tag = formData.tag || ''
  payload.remark = formData.remark || ''
  payload.model_mapping = formData.model_mapping || ''
  payload.status_code_mapping = formData.status_code_mapping || ''
  payload.param_override = formData.param_override || ''
  payload.header_override = formData.header_override || ''

  return payload
}

// ============================================================================
// Validation Helpers
// ============================================================================

/**
 * Validate JSON string
 */
export function validateJSON(value: string): boolean {
  if (!value || value.trim() === '') return true
  try {
    JSON.parse(value)
    return true
  } catch {
    return false
  }
}

/**
 * Validate model mapping format
 */
export function validateModelMapping(value: string): boolean {
  if (!value || value.trim() === '') return true
  return validateJSON(value)
}

/**
 * Parse models string to array
 */
export function parseModels(models: string): string[] {
  if (!models) return []
  return models
    .split(',')
    .map((m) => m.trim())
    .filter((m) => m.length > 0)
}

/**
 * Parse groups string to array
 */
export function parseGroups(groups: string): string[] {
  if (!groups) return []
  return groups
    .split(',')
    .map((g) => g.trim())
    .filter((g) => g.length > 0)
}

/**
 * Format models array to string
 */
export function formatModels(models: string[]): string {
  return models.join(',')
}

/**
 * Format groups array to string
 */
export function formatGroups(groups: string[]): string {
  return groups.join(',')
}
