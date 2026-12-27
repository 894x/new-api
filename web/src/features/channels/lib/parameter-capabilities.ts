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
import type { TFunction } from 'i18next'

import {
  IMAGE_TRANSFORMS,
  type ParameterCapability,
  type ParameterCapabilityConfig,
  type ParameterPolicyScope,
  type VideoMediaCapability,
} from '../types'

export const REQUEST_BODY_SIZE_CAPABILITY = '$request.body_size_bytes'
export const IMAGE_INPUT_CAPABILITY = '$request.image_input'
export const VIDEO_INPUT_CAPABILITY = '$request.video_input'

export function capabilityLabel(
  path: string,
  t: (key: string) => string
): string {
  if (path === IMAGE_INPUT_CAPABILITY) return t('Image input')
  if (path === VIDEO_INPUT_CAPABILITY) return t('Video input')
  return path
}

// Match dto.IsParameterMediaPath, including protocol-specific legacy paths.
const mediaFields = new Set([
  'image',
  'images',
  'image_url',
  'image_urls',
  'imageUrl',
  'imageUrls',
  'image_base64',
  'image_refs',
  'image_tail',
  'input_image',
  'input_images',
  'reference_image',
  'reference_images',
  'first_frame_image',
  'last_frame_image',
  'first_frame_url',
  'last_frame_url',
  'start_frame',
  'end_frame',
  'img_url',
  'input_reference',
  'video',
  'videos',
  'video_url',
  'video_urls',
  'videoUrl',
  'videoUrls',
  'input_video',
  'input_videos',
  'reference_video',
  'reference_videos',
  'video_refs',
  'video_reference',
])

export function isMediaCapabilityPath(path: string): boolean {
  if (path === IMAGE_INPUT_CAPABILITY || path === VIDEO_INPUT_CAPABILITY) {
    return true
  }
  const field = path.endsWith('.url') ? path.slice(0, -4) : path
  return (
    mediaFields.has(field.slice(field.lastIndexOf('.') + 1)) ||
    /(?:^|\.)(?:content\.\*\.source|parts\.\*\.(?:inlineData|inline_data|fileData|file_data))$/.test(
      path
    )
  )
}

// V1 also allowed conversions on custom vendor fields.
export function hasMediaCapability(
  path: string,
  rule?: ParameterCapability
): boolean {
  return (
    isMediaCapabilityPath(path) ||
    !!rule?.media ||
    !!rule?.transform?.startsWith('image_') ||
    rule?.transform === 'video_url_to_base64'
  )
}

export const IMAGE_FORMAT_OPTIONS = Object.values(IMAGE_TRANSFORMS).map(
  (label) => ({
    label,
    value: `image/${label.toLowerCase()}`,
  })
)

export function imageFormatLabels(formats: string[]): string {
  return formats
    .map(
      (format) =>
        IMAGE_FORMAT_OPTIONS.find((option) => option.value === format)?.label ??
        format
    )
    .join(', ')
}

function validAcceptedFormats(formats: unknown, transform: unknown): boolean {
  if (formats === undefined) return true
  if (!Array.isArray(formats)) return false
  return (
    formats.length === 0 ||
    (isImageTransform(transform) &&
      formats.length <= IMAGE_FORMAT_OPTIONS.length &&
      new Set(formats).size === formats.length &&
      formats.every((format) =>
        IMAGE_FORMAT_OPTIONS.some((item) => item.value === format)
      ))
  )
}

export const PARAMETER_CAPABILITY_CATALOG = [
  { path: REQUEST_BODY_SIZE_CAPABILITY, category: 'Request', kind: 'number' },
  { path: 'duration', category: 'Multimodal', kind: 'number' },
  { path: 'resolution', category: 'Multimodal', kind: 'enum' },
  { path: 'ratio', category: 'Multimodal', kind: 'enum' },
  { path: 'service_tier', category: 'Output', kind: 'enum' },
  { path: 'temperature', category: 'Sampling', kind: 'number' },
  { path: 'top_p', category: 'Sampling', kind: 'number' },
  { path: 'top_k', category: 'Sampling', kind: 'number' },
  { path: 'max_tokens', category: 'Output', kind: 'number' },
  { path: 'max_completion_tokens', category: 'Output', kind: 'number' },
  { path: 'max_output_tokens', category: 'Output', kind: 'number' },
  { path: 'n', category: 'Output', kind: 'number' },
  { path: 'stop', category: 'Output', kind: 'enum' },
  { path: 'reasoning_effort', category: 'Reasoning', kind: 'enum' },
  { path: 'thinking.type', category: 'Reasoning', kind: 'enum' },
  { path: 'tools', category: 'Tools', kind: 'presence' },
  { path: 'tool_choice', category: 'Tools', kind: 'enum' },
  { path: 'parallel_tool_calls', category: 'Tools', kind: 'presence' },
  { path: 'response_format.type', category: 'Output', kind: 'enum' },
  {
    path: 'messages.*.content.*.image_url',
    category: 'Multimodal',
    kind: 'presence',
  },
  { path: 'size', category: 'Multimodal', kind: 'enum' },
  {
    path: 'messages.*.content.*.input_audio',
    category: 'Multimodal',
    kind: 'presence',
  },
  {
    path: 'messages.*.content.*.audio_url',
    category: 'Multimodal',
    kind: 'presence',
  },
  {
    path: 'messages.*.content.*.video_url',
    category: 'Multimodal',
    kind: 'presence',
  },
  {
    path: 'messages.*.content.*.video_url.url',
    category: 'Multimodal',
    kind: 'presence',
  },
  {
    path: 'messages.*.content.*.source',
    category: 'Multimodal',
    kind: 'presence',
  },
  {
    path: 'input.*.content.*.image_url',
    category: 'Multimodal',
    kind: 'presence',
  },
  {
    path: 'contents.*.parts.*.inlineData',
    category: 'Multimodal',
    kind: 'presence',
  },
  {
    path: 'input.*.content.*.input_audio',
    category: 'Multimodal',
    kind: 'presence',
  },
  {
    path: 'input.*.content.*.video_url',
    category: 'Multimodal',
    kind: 'presence',
  },
  { path: 'quality', category: 'Multimodal', kind: 'enum' },
] as const

export type ParameterCapabilityCatalogItem =
  (typeof PARAMETER_CAPABILITY_CATALOG)[number]

export interface ResolvedParameterCapability {
  capability: ParameterCapability
  source: string
}

export interface CapabilityEvaluation {
  parameter: string
  status: 'compatible' | 'rejected' | 'dropped' | 'clamped' | 'pending'
  reason:
    | 'compatible'
    | 'unsupported'
    | 'required'
    | 'non_empty'
    | 'number_required'
    | 'minimum'
    | 'maximum'
    | 'allowed_values'
    | 'media_download_required'
    | 'image_conversion_required'
    | 'media_validation_required'
  constraint?: number | string
  from?: unknown
  to?: unknown
}

export interface CapabilityEvaluationResult {
  compatible: boolean
  request: Record<string, unknown>
  evaluations: CapabilityEvaluation[]
}

export interface ParameterCapabilityConfigError {
  code:
    | 'selector_required'
    | 'invalid_path'
    | 'inverted_range'
    | 'clamp_without_boundary'
    | 'unsafe_billing_action'
    | 'unsupported_required'
    | 'invalid_media_constraints'
    | 'invalid_accepted_formats'
    | 'invalid_request_body_size'
    | 'invalid_presence_constraints'
    | 'invalid_policy_scope'
  scope: string
  path?: string
}

const PARAMETER_PATH_PATTERN =
  /^[A-Za-z_][A-Za-z0-9_-]*(?:\.(?:[A-Za-z_][A-Za-z0-9_-]*|\*))*$/
const BILLING_SENSITIVE_PARAMETER_PATHS = new Set([
  'max_tokens',
  'max_completion_tokens',
  'max_output_tokens',
  'maxTokens',
  'maxCompletionTokens',
  'maxOutputTokens',
  'max_tokens_to_sample',
  'maxTokensToSample',
  'generation_config.max_output_tokens',
  'generationConfig.maxOutputTokens',
  'inferenceConfig.maxTokens',
  'n',
  'seconds',
  'duration',
])

const userBillingFields = new Set([
  'n',
  'maxtokens',
  'maxcompletiontokens',
  'maxoutputtokens',
  'maxtokenstosample',
  'seconds',
  'duration',
  'durationseconds',
  'resolution',
  'quality',
  'size',
  'batchsize',
  'batchcount',
  'imagecount',
  'numimages',
  'samplecount',
])

export function isBillingSensitiveParameter(
  path: string,
  userScope = false
): boolean {
  if (BILLING_SENSITIVE_PARAMETER_PATHS.has(path)) return true
  if (!userScope) return false
  const leaf = path
    .slice(path.lastIndexOf('.') + 1)
    .toLowerCase()
    .replaceAll(/[_-]/g, '')
  return userBillingFields.has(leaf)
}

export function isVideoMediaParameterPath(path: string): boolean {
  return /\.(?:video_url(?:\.url)?|source)$/.test(path)
}

export function isImageTransform(
  value: unknown
): value is keyof typeof IMAGE_TRANSFORMS {
  return typeof value === 'string' && Object.hasOwn(IMAGE_TRANSFORMS, value)
}

export function inputConversionLabel(
  transform: NonNullable<ParameterCapability['transform']>,
  t: TFunction
): string {
  if (isImageTransform(transform)) {
    return t('Convert image to {{format}}', {
      format: IMAGE_TRANSFORMS[transform],
    })
  }
  const labels = {
    none: t('No conversion'),
    image_url_to_base64: t('Image URL to Base64'),
    audio_url_to_base64: t('Audio URL to Base64'),
    video_url_to_base64: t('Video URL to Base64'),
  }
  return labels[transform]
}

export function createEmptyParameterCapabilityConfig(): ParameterCapabilityConfig {
  return { defaults: {}, rules: [] }
}

export type ParameterCapabilityConfigParseResult =
  | { success: true; config: ParameterCapabilityConfig }
  | { success: false; error: 'invalid_json' | 'invalid_schema' }

export function parseParameterCapabilityConfigStrict(
  value: string,
  policyScope?: ParameterPolicyScope
): ParameterCapabilityConfigParseResult {
  const trimmed = value.trim()
  if (!trimmed) {
    return { success: true, config: createEmptyParameterCapabilityConfig() }
  }

  let parsed: unknown
  try {
    parsed = JSON.parse(trimmed)
  } catch {
    return { success: false, error: 'invalid_json' }
  }

  if (!isPlainRecord(parsed) || !hasOnlyKeys(parsed, ['defaults', 'rules'])) {
    return { success: false, error: 'invalid_schema' }
  }

  const defaults = parsed.defaults ?? {}
  const rules = parsed.rules ?? []
  if (
    !isParameterCapabilityMap(defaults) ||
    !Array.isArray(rules) ||
    !rules.every(isModelParameterCapabilityRule) ||
    (!policyScope &&
      [defaults, ...rules.map((rule) => rule.parameters ?? {})].some(
        (parameters) =>
          Object.values(parameters).some(
            (rule) => rule.selection_path !== undefined
          )
      ))
  ) {
    return { success: false, error: 'invalid_schema' }
  }

  return {
    success: true,
    config: {
      defaults,
      rules: rules.map((rule) => ({
        ...(rule.name === undefined ? {} : { name: rule.name }),
        selector: rule.selector,
        parameters: rule.parameters ?? {},
      })),
    },
  }
}

function isPlainRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function hasOnlyKeys(
  value: Record<string, unknown>,
  allowedKeys: readonly string[]
): boolean {
  const allowed = new Set(allowedKeys)
  return Object.keys(value).every((key) => allowed.has(key))
}

function isParameterCapabilityMap(
  value: unknown
): value is Record<string, ParameterCapability> {
  return (
    isPlainRecord(value) && Object.values(value).every(isParameterCapability)
  )
}

function isParameterCapability(value: unknown): value is ParameterCapability {
  if (
    !isPlainRecord(value) ||
    !hasOnlyKeys(value, [
      'supported',
      'required',
      'non_empty',
      'min',
      'max',
      'allowed_values',
      'on_violation',
      'participate_in_selection',
      'selection_path',
      'transform',
      'accepted_formats',
      'media',
    ])
  ) {
    return false
  }

  return (
    validAcceptedFormats(value.accepted_formats, value.transform) &&
    (value.media === undefined || isVideoMediaCapability(value.media)) &&
    (value.transform === undefined ||
      isImageTransform(value.transform) ||
      (typeof value.transform === 'string' &&
        [
          'none',
          'image_url_to_base64',
          'audio_url_to_base64',
          'video_url_to_base64',
        ].includes(value.transform))) &&
    (value.supported === undefined || typeof value.supported === 'boolean') &&
    (value.required === undefined || typeof value.required === 'boolean') &&
    (value.non_empty === undefined || typeof value.non_empty === 'boolean') &&
    (value.selection_path === undefined ||
      typeof value.selection_path === 'string') &&
    (value.min === undefined ||
      (typeof value.min === 'number' && Number.isFinite(value.min))) &&
    (value.max === undefined ||
      (typeof value.max === 'number' && Number.isFinite(value.max))) &&
    (value.allowed_values === undefined ||
      (Array.isArray(value.allowed_values) &&
        value.allowed_values.every((item) => typeof item === 'string'))) &&
    (value.on_violation === undefined ||
      value.on_violation === 'reject' ||
      value.on_violation === 'drop' ||
      value.on_violation === 'clamp') &&
    (value.participate_in_selection === undefined ||
      typeof value.participate_in_selection === 'boolean')
  )
}

export function isVideoMediaCapability(
  value: unknown
): value is VideoMediaCapability {
  if (
    !isPlainRecord(value) ||
    !hasOnlyKeys(value, ['kind', 'formats', 'conversions'])
  ) {
    return false
  }
  if (value.kind !== undefined && value.kind !== 'video') {
    return false
  }
  if (value.formats !== undefined) {
    if (
      !isPlainRecord(value.formats) ||
      !hasOnlyKeys(value.formats, ['url', 'base64'])
    ) {
      return false
    }
    for (const format of Object.values(value.formats)) {
      if (
        !isPlainRecord(format) ||
        !hasOnlyKeys(format, ['supported', 'max_media_bytes'])
      ) {
        return false
      }
      if (
        format.supported !== undefined &&
        typeof format.supported !== 'boolean'
      ) {
        return false
      }
      if (
        format.max_media_bytes !== undefined &&
        (typeof format.max_media_bytes !== 'number' ||
          !Number.isSafeInteger(format.max_media_bytes) ||
          format.max_media_bytes <= 0 ||
          format.max_media_bytes > 2 ** 40)
      ) {
        return false
      }
    }
  }
  if (value.conversions !== undefined) {
    if (
      !isPlainRecord(value.conversions) ||
      !hasOnlyKeys(value.conversions, ['url_to_base64', 'base64_to_url'])
    ) {
      return false
    }
    if (
      !Object.values(value.conversions).every(
        (enabled) => typeof enabled === 'boolean' || enabled === undefined
      )
    ) {
      return false
    }
  }
  return true
}

export function mergeVideoMediaCapability(
  base?: VideoMediaCapability,
  override?: VideoMediaCapability
): VideoMediaCapability | undefined {
  if (!base && !override) return undefined
  return {
    kind: override?.kind ?? base?.kind,
    formats: {
      url: {
        ...base?.formats?.url,
        ...Object.fromEntries(
          Object.entries(override?.formats?.url ?? {}).filter(
            ([, value]) => value !== undefined
          )
        ),
      },
      base64: {
        ...base?.formats?.base64,
        ...Object.fromEntries(
          Object.entries(override?.formats?.base64 ?? {}).filter(
            ([, value]) => value !== undefined
          )
        ),
      },
    },
    conversions: {
      url_to_base64:
        override?.conversions?.url_to_base64 ??
        base?.conversions?.url_to_base64,
      base64_to_url:
        override?.conversions?.base64_to_url ??
        base?.conversions?.base64_to_url,
    },
  }
}

function isModelParameterCapabilityRule(value: unknown): value is {
  name?: string
  selector: { type: 'pattern' | 'exact'; value: string }
  parameters?: Record<string, ParameterCapability>
} {
  if (
    !isPlainRecord(value) ||
    !hasOnlyKeys(value, ['name', 'selector', 'parameters']) ||
    (value.name !== undefined && typeof value.name !== 'string') ||
    !isPlainRecord(value.selector) ||
    !hasOnlyKeys(value.selector, ['type', 'value']) ||
    (value.selector.type !== 'pattern' && value.selector.type !== 'exact') ||
    typeof value.selector.value !== 'string'
  ) {
    return false
  }

  return (
    value.parameters === undefined || isParameterCapabilityMap(value.parameters)
  )
}

export function parseParameterCapabilityConfig(
  value: string
): ParameterCapabilityConfig {
  if (!value.trim()) return createEmptyParameterCapabilityConfig()
  try {
    const parsed = JSON.parse(value) as ParameterCapabilityConfig
    return {
      defaults: parsed.defaults || {},
      rules: Array.isArray(parsed.rules) ? parsed.rules : [],
    }
  } catch {
    return createEmptyParameterCapabilityConfig()
  }
}

export function stringifyParameterCapabilityConfig(
  config: ParameterCapabilityConfig
): string {
  const defaults = config.defaults || {}
  const rules = (config.rules || []).filter(
    (rule) =>
      rule.selector.value.trim() &&
      Object.keys(rule.parameters || {}).length > 0
  )
  if (Object.keys(defaults).length === 0 && rules.length === 0) return ''
  return JSON.stringify({ defaults, rules }, null, 2)
}

export function resolveParameterCapabilities(
  config: ParameterCapabilityConfig,
  model: string
): Record<string, ResolvedParameterCapability> {
  const result: Record<string, ResolvedParameterCapability> = {}
  mergeCapabilities(result, config.defaults || {}, 'Channel default')

  for (const rule of config.rules || []) {
    if (
      rule.selector.type === 'pattern' &&
      modelMatchesPattern(model, rule.selector.value)
    ) {
      mergeCapabilities(
        result,
        rule.parameters || {},
        rule.name || rule.selector.value
      )
    }
  }
  for (const rule of config.rules || []) {
    if (
      rule.selector.type === 'exact' &&
      model === rule.selector.value.trim()
    ) {
      mergeCapabilities(
        result,
        rule.parameters || {},
        rule.name || rule.selector.value
      )
    }
  }
  return result
}

export function validateParameterCapabilityConfig(
  config: ParameterCapabilityConfig,
  userScope = false,
  policyScope?: ParameterPolicyScope,
  models: string[] = []
): ParameterCapabilityConfigError[] {
  const errors: ParameterCapabilityConfigError[] = []
  validateCapabilityMap(
    config.defaults || {},
    userScope ? 'User override' : 'Channel default',
    errors,
    userScope,
    policyScope
  )
  for (const [index, rule] of (config.rules || []).entries()) {
    const label =
      rule.name?.trim() || rule.selector.value.trim() || `#${index + 1}`
    if (!rule.selector.value.trim()) {
      errors.push({ code: 'selector_required', scope: label })
    }
    validateCapabilityMap(
      rule.parameters || {},
      label,
      errors,
      userScope,
      policyScope
    )
  }
  if (policyScope && !errors.length && config.rules?.length) {
    const names = new Set([
      ...models,
      ...config.rules
        .filter((rule) => rule.selector.type === 'exact')
        .map((rule) => rule.selector.value.trim()),
    ])
    for (const name of names) {
      const resolved = resolveParameterCapabilities(config, name)
      const parameters = Object.fromEntries(
        Object.entries(resolved).map(([path, rule]) => [path, rule.capability])
      )
      validateCapabilityMap(parameters, name, errors, userScope, policyScope)
    }
  }
  return errors
}

export function evaluateParameterCapabilities(
  config: ParameterCapabilityConfig,
  model: string,
  input: Record<string, unknown>,
  requestBodySize = new TextEncoder().encode(JSON.stringify(input)).byteLength,
  stage?: 'selection' | 'final' | 'passthrough'
): CapabilityEvaluationResult {
  const request = structuredClone(input)
  const evaluations: CapabilityEvaluation[] = []
  const resolved = resolveParameterCapabilities(config, model)

  for (const parameter of Object.keys(resolved).sort()) {
    const capability = resolved[parameter].capability
    if (stage === 'selection' && !capability.participate_in_selection) continue
    if (
      parameter === REQUEST_BODY_SIZE_CAPABILITY &&
      (!capability.participate_in_selection ||
        stage === 'final' ||
        stage === 'passthrough')
    ) {
      continue
    }
    const action =
      stage === 'selection' || stage === 'passthrough'
        ? 'reject'
        : capability.on_violation || 'reject'
    const currentValues =
      parameter === REQUEST_BODY_SIZE_CAPABILITY
        ? [{ path: parameter, value: requestBodySize }]
        : getPathValues(request, parameter, capability.required === true)
    if (action === 'drop') currentValues.reverse()
    const imageConversion = isImageTransform(capability.transform)
    for (const current of currentValues) {
      if (imageConversion && /\.(inlineData|inline_data)$/.test(current.path)) {
        if (
          !isPlainRecord(current.value) ||
          ![current.value.mimeType, current.value.mime_type].some(
            (mime) => typeof mime === 'string' && mime.startsWith('image/')
          )
        ) {
          continue
        }
      }
      if (
        (capability.media || imageConversion) &&
        current.path.endsWith('.source')
      ) {
        const kind = imageConversion ? 'image' : 'video'
        const blockType = getPathValues(
          request,
          `${current.path.slice(0, -7)}.type`
        )[0]?.value
        const mimeType = isPlainRecord(current.value)
          ? current.value.media_type
          : undefined
        if (
          blockType !== kind &&
          !(typeof mimeType === 'string' && mimeType.startsWith(`${kind}/`))
        ) {
          continue
        }
      }
      if (current.value === undefined) {
        if (capability.required) {
          evaluations.push({
            parameter: current.path,
            status: 'rejected',
            reason: 'required',
          })
        }
        continue
      }
      const empty =
        capability.non_empty === true &&
        (current.value === null ||
          (typeof current.value === 'string' &&
            /^\p{White_Space}*$/u.test(current.value)) ||
          (Array.isArray(current.value) && current.value.length === 0) ||
          (isRecord(current.value) && Object.keys(current.value).length === 0))
      if (empty) {
        evaluations.push({
          parameter: current.path,
          status: 'rejected',
          reason: 'non_empty',
          from: current.value,
        })
        continue
      }
      if (capability.media && capability.supported !== false) {
        evaluations.push({
          parameter: current.path,
          status: 'pending',
          reason: 'media_validation_required',
        })
        continue
      }
      if (
        capability.transform &&
        capability.transform !== 'none' &&
        capability.supported !== false
      ) {
        if (imageConversion) {
          evaluations.push({
            parameter: current.path,
            status: 'pending',
            reason: 'image_conversion_required',
          })
          continue
        }
        let source: unknown = current.value
        if (isPlainRecord(current.value)) {
          source = current.value.url ?? current.value.data
        }
        if (typeof source === 'string' && /^https?:\/\//i.test(source)) {
          evaluations.push({
            parameter: current.path,
            status: 'pending',
            reason: 'media_download_required',
          })
          continue
        }
      }
      let reason: CapabilityEvaluation['reason'] | '' = ''
      let constraint: number | string | undefined
      let clampValue: number | undefined

      if (capability.supported === false) {
        reason = 'unsupported'
      } else if (capability.min !== undefined || capability.max !== undefined) {
        if (typeof current.value !== 'number') {
          reason = 'number_required'
        } else if (
          capability.min !== undefined &&
          current.value < capability.min
        ) {
          reason = 'minimum'
          constraint = capability.min
          clampValue = capability.min
        } else if (
          capability.max !== undefined &&
          current.value > capability.max
        ) {
          reason = 'maximum'
          constraint = capability.max
          clampValue = capability.max
        }
      }

      if (
        !reason &&
        capability.allowed_values?.length &&
        !capability.allowed_values.includes(String(current.value))
      ) {
        reason = 'allowed_values'
        constraint = capability.allowed_values.join(', ')
      }

      if (!reason) {
        evaluations.push({
          parameter: current.path,
          status: 'compatible',
          reason: 'compatible',
          from: current.value,
        })
        continue
      }

      if (action === 'drop') {
        deletePathValue(request, current.path)
        evaluations.push({
          parameter: current.path,
          status: 'dropped',
          reason,
          constraint,
          from: current.value,
        })
        continue
      }
      if (action === 'clamp' && clampValue !== undefined) {
        if (
          stage === 'final' &&
          capability.allowed_values?.length &&
          !capability.allowed_values.includes(String(clampValue))
        ) {
          evaluations.push({
            parameter: current.path,
            status: 'rejected',
            reason: 'allowed_values',
            constraint: capability.allowed_values.join(', '),
            from: current.value,
          })
          continue
        }
        setPathValue(request, current.path, clampValue)
        evaluations.push({
          parameter: current.path,
          status: 'clamped',
          reason,
          constraint,
          from: current.value,
          to: clampValue,
        })
        continue
      }
      evaluations.push({
        parameter: current.path,
        status: 'rejected',
        reason,
        constraint,
        from: current.value,
      })
    }
  }

  return {
    compatible: !evaluations.some((item) => item.status === 'rejected'),
    request,
    evaluations,
  }
}

function mergeCapabilities(
  target: Record<string, ResolvedParameterCapability>,
  source: Record<string, ParameterCapability>,
  sourceLabel: string
): void {
  for (const [path, override] of Object.entries(source)) {
    const current = target[path]?.capability || {}
    const definedOverride = Object.fromEntries(
      Object.entries(override).filter(([, value]) => value !== undefined)
    )
    target[path] = {
      capability: {
        ...current,
        ...definedOverride,
        transform: override.transform ?? current.transform,
        accepted_formats: override.transform
          ? override.accepted_formats
          : current.accepted_formats,
        media: mergeVideoMediaCapability(current.media, override.media),
        allowed_values: override.allowed_values?.length
          ? override.allowed_values
          : current.allowed_values,
      },
      source: sourceLabel,
    }
  }
}

function modelMatchesPattern(model: string, pattern: string): boolean {
  const escaped = pattern
    .trim()
    .replaceAll(/[.+^${}()|[\]\\]/g, '\\$&')
    .replaceAll('*', '.*')
    .replaceAll('?', '.')
  try {
    return new RegExp(`^${escaped}$`).test(model)
  } catch {
    return false
  }
}

function validateCapabilityMap(
  parameters: Record<string, ParameterCapability>,
  scope: string,
  errors: ParameterCapabilityConfigError[],
  userScope: boolean,
  policyScope?: ParameterPolicyScope
): void {
  for (const [path, capability] of Object.entries(parameters)) {
    if (policyScope && isMediaCapabilityPath(path)) {
      if (
        path !== IMAGE_INPUT_CAPABILITY &&
        path !== VIDEO_INPUT_CAPABILITY &&
        !PARAMETER_PATH_PATTERN.test(path)
      ) {
        errors.push({ code: 'invalid_path', scope, path })
      } else if (
        typeof capability.supported !== 'boolean' ||
        Object.entries(capability).some(
          ([key, value]) => key !== 'supported' && value !== undefined
        )
      ) {
        errors.push({ code: 'invalid_policy_scope', scope, path })
      }
      continue
    }
    if (policyScope && capability.media !== undefined) {
      errors.push({ code: 'invalid_policy_scope', scope, path })
      continue
    }
    if (
      policyScope &&
      (capability.on_violation !== undefined ||
        capability.transform !== undefined ||
        capability.accepted_formats !== undefined ||
        (policyScope !== 'channel' &&
          capability.participate_in_selection !== undefined) ||
        (capability.selection_path !== undefined &&
          (policyScope !== 'channel' ||
            path === REQUEST_BODY_SIZE_CAPABILITY ||
            !PARAMETER_PATH_PATTERN.test(capability.selection_path))))
    ) {
      errors.push({ code: 'invalid_policy_scope', scope, path })
    }
    if (
      (userScope || policyScope) &&
      capability.required &&
      capability.supported === false
    ) {
      errors.push({ code: 'unsupported_required', scope, path })
    }
    if (
      !validAcceptedFormats(capability.accepted_formats, capability.transform)
    ) {
      errors.push({ code: 'invalid_accepted_formats', scope, path })
    }
    if (path === REQUEST_BODY_SIZE_CAPABILITY) {
      const invalidByteRange = [capability.min, capability.max].some(
        (value) =>
          value !== undefined && (!Number.isSafeInteger(value) || value < 0)
      )
      if (
        capability.transform !== undefined ||
        capability.supported !== undefined ||
        capability.required !== undefined ||
        capability.non_empty !== undefined ||
        Boolean(capability.allowed_values?.length) ||
        (capability.on_violation !== undefined &&
          capability.on_violation !== 'reject') ||
        invalidByteRange
      ) {
        errors.push({ code: 'invalid_request_body_size', scope, path })
      }
      if (
        capability.min !== undefined &&
        capability.max !== undefined &&
        capability.min > capability.max
      ) {
        errors.push({ code: 'inverted_range', scope, path })
      }
      continue
    }
    if (
      (capability.required === true || capability.non_empty === true) &&
      capability.on_violation !== undefined &&
      capability.on_violation !== 'reject'
    ) {
      errors.push({ code: 'invalid_presence_constraints', scope, path })
    }
    if (
      capability.media &&
      (isImageTransform(capability.transform) ||
        !isVideoMediaCapability(capability.media) ||
        !isVideoMediaParameterPath(path) ||
        (capability.on_violation !== undefined &&
          capability.on_violation !== 'reject'))
    ) {
      errors.push({ code: 'invalid_media_constraints', scope, path })
    }
    if (
      (capability.media ||
        (capability.transform && capability.transform !== 'none')) &&
      (isBillingSensitiveParameter(path, userScope) ||
        capability.min !== undefined ||
        capability.max !== undefined ||
        capability.allowed_values?.length)
    ) {
      errors.push({ code: 'invalid_media_constraints', scope, path })
    }
    if (!PARAMETER_PATH_PATTERN.test(path)) {
      errors.push({ code: 'invalid_path', scope, path })
    }
    if (
      capability.min !== undefined &&
      capability.max !== undefined &&
      capability.min > capability.max
    ) {
      errors.push({ code: 'inverted_range', scope, path })
    }
    if (
      capability.on_violation === 'clamp' &&
      capability.min === undefined &&
      capability.max === undefined
    ) {
      errors.push({ code: 'clamp_without_boundary', scope, path })
    }
    if (
      isBillingSensitiveParameter(path, userScope) &&
      capability.on_violation !== undefined &&
      capability.on_violation !== 'reject'
    ) {
      errors.push({ code: 'unsafe_billing_action', scope, path })
    }
  }
}

function getPathValues(
  object: Record<string, unknown>,
  path: string,
  includeMissingLeaf = false
): Array<{ path: string; value: unknown }> {
  const parts = path.split('.')
  const matches: Array<{ path: string; value: unknown }> = []

  function visit(current: unknown, index: number, concrete: string[]): void {
    if (index === parts.length) {
      matches.push({ path: concrete.join('.'), value: current })
      return
    }
    const part = parts[index]
    if (part === '*') {
      if (Array.isArray(current)) {
        current.forEach((value, arrayIndex) =>
          visit(value, index + 1, [...concrete, String(arrayIndex)])
        )
      } else if (isRecord(current)) {
        for (const key of Object.keys(current).sort()) {
          visit(current[key], index + 1, [...concrete, key])
        }
      }
      return
    }
    if (Array.isArray(current)) {
      const arrayIndex = Number(part)
      if (
        Number.isInteger(arrayIndex) &&
        arrayIndex >= 0 &&
        arrayIndex < current.length
      ) {
        visit(current[arrayIndex], index + 1, [...concrete, part])
      }
      return
    }
    if (isRecord(current) && part in current) {
      visit(current[part], index + 1, [...concrete, part])
    } else if (
      includeMissingLeaf &&
      isRecord(current) &&
      index === parts.length - 1
    ) {
      visit(undefined, index + 1, [...concrete, part])
    }
  }

  visit(object, 0, [])
  if (includeMissingLeaf && !parts.includes('*') && matches.length === 0) {
    matches.push({ path, value: undefined })
  }
  return matches
}

function setPathValue(
  object: Record<string, unknown>,
  path: string,
  value: unknown
): void {
  const parts = path.split('.')
  let current: unknown = object
  for (let index = 0; index < parts.length - 1; index += 1) {
    const part = parts[index]
    if (Array.isArray(current)) {
      const arrayIndex = Number(part)
      if (
        !Number.isInteger(arrayIndex) ||
        arrayIndex < 0 ||
        arrayIndex >= current.length
      ) {
        return
      }
      current = current[arrayIndex]
      continue
    }
    if (!isRecord(current) || !(part in current)) return
    current = current[part]
  }
  const last = parts.at(-1) as string
  if (Array.isArray(current)) {
    const arrayIndex = Number(last)
    if (
      Number.isInteger(arrayIndex) &&
      arrayIndex >= 0 &&
      arrayIndex < current.length
    ) {
      current[arrayIndex] = value
    }
  } else if (isRecord(current)) {
    current[last] = value
  }
}

function deletePathValue(object: Record<string, unknown>, path: string): void {
  const parts = path.split('.')
  let current: unknown = object
  for (let index = 0; index < parts.length - 1; index += 1) {
    const part = parts[index]
    if (Array.isArray(current)) {
      const arrayIndex = Number(part)
      if (
        !Number.isInteger(arrayIndex) ||
        arrayIndex < 0 ||
        arrayIndex >= current.length
      ) {
        return
      }
      current = current[arrayIndex]
      continue
    }
    if (!isRecord(current) || !(part in current)) return
    current = current[part]
  }
  const last = parts.at(-1) as string
  if (Array.isArray(current)) {
    const arrayIndex = Number(last)
    if (
      Number.isInteger(arrayIndex) &&
      arrayIndex >= 0 &&
      arrayIndex < current.length
    ) {
      current.splice(arrayIndex, 1)
    }
  } else if (isRecord(current)) {
    delete current[last]
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}
