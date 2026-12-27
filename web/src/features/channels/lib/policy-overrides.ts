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
import type { ParameterPolicyScope, VideoMediaCapability } from '../types'
import {
  IMAGE_FORMAT_OPTIONS,
  isMediaCapabilityPath,
  isVideoMediaCapability,
} from './parameter-capabilities'

export type PolicyActionOptions = {
  min?: number
  max?: number
  allowed_values?: string[]
  supported?: boolean
  non_empty?: boolean
  target?: string
  kind?: string
  accepted_formats?: string[]
}

export const policyModes = new Set(['clamp', 'drop_invalid', 'convert_media'])
const channelOnlyModes = new Set([
  'pass_headers',
  'set_header',
  'delete_header',
  'copy_header',
  'move_header',
  'sync_fields',
])

export function policyModeAvailable(
  mode: string,
  scope?: ParameterPolicyScope
): boolean {
  if (!scope) return !policyModes.has(mode) && mode !== 'copy_from_header'
  return scope === 'channel' || !channelOnlyModes.has(mode)
}

function record(value: unknown): value is Record<string, unknown> {
  return !!value && typeof value === 'object' && !Array.isArray(value)
}

function videoDeliveryConditions(conditions: unknown): boolean {
  if (conditions === undefined) return true
  if (record(conditions)) {
    return Object.keys(conditions).every(
      (key) => key === 'model' || key === 'upstream_model'
    )
  }
  return (
    Array.isArray(conditions) &&
    conditions.every(
      (condition) =>
        record(condition) &&
        (condition.path === 'model' || condition.path === 'upstream_model') &&
        (condition.value_path === undefined || condition.value_path === '')
    )
  )
}

export function isMigratedVideoDelivery(
  value: unknown
): value is Record<string, unknown> & { delivery: VideoMediaCapability } {
  return (
    record(value) &&
    value.mode === 'convert_media' &&
    value.kind === 'video' &&
    value.target === 'auto' &&
    videoDeliveryConditions(value.conditions) &&
    isVideoMediaCapability(value.delivery)
  )
}

function validMediaConversion(
  op: Record<string, unknown>,
  scope: ParameterPolicyScope
): boolean {
  const path = String(op.path)
  const kind = op.kind
  const audio =
    kind === 'audio' ||
    (kind === undefined &&
      /(?:^|\.)(?:input_audio(?:\.data)?|audio_url(?:\.url)?)$/.test(path))
  if (scope !== 'channel' && (!audio || isMediaCapabilityPath(path))) {
    return false
  }
  if (op.delivery !== undefined || op.target === 'auto') {
    if (
      !isMigratedVideoDelivery(op) ||
      ['accepted_formats', 'value', 'from', 'to', 'keep_origin'].some((key) =>
        Object.hasOwn(op, key)
      )
    ) {
      return false
    }
    const url = op.delivery.formats?.url?.supported === true
    const base64 = op.delivery.formats?.base64?.supported === true
    return (
      (url || base64) &&
      (url || !op.delivery.conversions?.base64_to_url) &&
      (base64 || !op.delivery.conversions?.url_to_base64)
    )
  }
  const imageTarget = IMAGE_FORMAT_OPTIONS.some(
    ({ value }) => value === op.target
  )
  if (op.accepted_formats !== undefined) {
    const formats = op.accepted_formats
    if (
      !imageTarget ||
      !Array.isArray(formats) ||
      !formats.length ||
      new Set(formats).size !== formats.length ||
      !formats.every((item) =>
        IMAGE_FORMAT_OPTIONS.some(({ value }) => value === item)
      )
    ) {
      return false
    }
  }
  if (audio) return op.target === 'base64'
  if (kind === 'image') return op.target === 'base64' || imageTarget
  if (
    kind === 'video' ||
    (kind === undefined &&
      (/(?:^|\.)video_url(?:\.url)?$/.test(path) ||
        (path.endsWith('.source') && !imageTarget)))
  ) {
    // Plain embedding on a custom path has no delivery constraints.
    if (
      op.target === 'base64' &&
      !/\.(?:video_url(?:\.url)?|source)$/.test(path)
    ) {
      return true
    }
    return (
      (op.target === 'url' || op.target === 'base64') &&
      videoDeliveryConditions(op.conditions)
    )
  }
  if (kind !== undefined) return false
  return (
    imageTarget ||
    (op.target === 'base64' && /(?:^|\.)image_url(?:\.url)?$/.test(path))
  )
}

export function policyActionOptions(
  operation: Record<string, unknown>
): PolicyActionOptions {
  const options: PolicyActionOptions = {}
  for (const field of [
    'min',
    'max',
    'allowed_values',
    'supported',
    'non_empty',
    'target',
    'kind',
    'accepted_formats',
  ]) {
    if (Object.hasOwn(operation, field)) {
      Object.assign(options, { [field]: operation[field] })
    }
  }
  return options
}

// The server compiles the policy. These checks give immediate feedback for
// common scope mistakes without evaluating conditions or changing the body.
export function validatePolicyOverride(
  value: unknown,
  scope: ParameterPolicyScope,
  t: (key: string, options?: Record<string, unknown>) => string
): string {
  if (!record(value)) return t('Parameter override must be a valid JSON object')
  const operations = value.operations ?? []
  if (!Array.isArray(operations)) return t('Parameter configuration error')
  const channelOnly =
    /^(upstream_model|is_retry|retry|retry_index|is_channel_test|last_error[^.]*|channel|channel_id|channel_type|channel_name)(\.|$)/
  const protectedPath =
    /^(user_id|user_group|token_group|using_group|routing_group|original_model|model|request_path|request_headers|header_override|token_id|group)(\.|$)/
  for (const key of Object.keys(value)) {
    if (protectedPath.test(key) || channelOnly.test(key)) {
      return t('This policy cannot change routing or identity fields.')
    }
  }
  for (const [index, op] of operations.entries()) {
    const line = index + 1
    if (!record(op) || typeof op.mode !== 'string') {
      return t('Parameter configuration error')
    }
    const unavailable = t(
      'Rule {{line}} is unavailable in this policy scope.',
      { line }
    )
    if (!policyModeAvailable(op.mode, scope)) return unavailable
    const targets = [op.path]
    if (op.mode === 'move' || op.mode === 'sync_fields') targets.push(op.from)
    if (['move', 'copy', 'sync_fields'].includes(op.mode)) targets.push(op.to)
    if (
      targets.some(
        (path) =>
          typeof path === 'string' &&
          (protectedPath.test(path) || channelOnly.test(path))
      )
    ) {
      return t('This policy cannot change routing or identity fields.')
    }
    if (scope !== 'channel') {
      const paths: unknown[] = []
      if (record(op.conditions)) paths.push(...Object.keys(op.conditions))
      if (Array.isArray(op.conditions)) {
        for (const condition of op.conditions) {
          if (record(condition)) {
            paths.push(condition.path, condition.value_path)
          }
        }
      }
      if (
        paths.some((path) => typeof path === 'string' && channelOnly.test(path))
      ) {
        return unavailable
      }
    }
    if (policyModes.has(op.mode)) {
      if (typeof op.path !== 'string' || !op.path.trim()) {
        return t('Rule {{line}} is missing target path', { line })
      }
      if (op.mode === 'convert_media') {
        if (!op.target) return t('Rule {{line}} is missing value', { line })
        if (!validMediaConversion(op, scope)) {
          return t(
            'Check the media type, path and target in rule {{line}}. Image and video conversions require a channel override.',
            { line }
          )
        }
        continue
      }
      const { min, max } = op
      if (
        (min !== undefined && !Number.isFinite(min)) ||
        (max !== undefined && !Number.isFinite(max)) ||
        (typeof min === 'number' && typeof max === 'number' && min > max)
      ) {
        return t('Parameter configuration error')
      }
      const hasOtherConstraint =
        op.mode === 'drop_invalid' &&
        (op.supported === false ||
          op.non_empty === true ||
          (Array.isArray(op.allowed_values) && op.allowed_values.length > 0))
      if (min === undefined && max === undefined && !hasOtherConstraint) {
        return t('Rule {{line}} needs a constraint.', { line })
      }
    }
  }
  return ''
}
