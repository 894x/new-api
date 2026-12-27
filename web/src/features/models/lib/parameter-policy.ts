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

import { resolveParameterCapabilities } from '@/features/channels/lib/parameter-capabilities'
import type { ParameterCapability } from '@/features/channels/types'

import type {
  BodyPolicy,
  ParameterPolicyRelease,
  PolicySources,
  UserBodyPolicy,
} from '../parameter-policy-api'

export const simulationSchema = z.object({
  user: z
    .string()
    .regex(/^\d+$/)
    .refine((value) => Number.isSafeInteger(Number(value))),
  group: z.string().trim().min(1),
  path: z
    .string()
    .trim()
    .regex(/^\/(?!\/)[^?#\r\n]+$/)
    .max(500),
  body: z.string().transform((raw, ctx): Record<string, unknown> => {
    try {
      const value = JSON.parse(raw)
      if (value && typeof value === 'object' && !Array.isArray(value)) {
        return value
      }
    } catch {
      // The form shows the same error for malformed text and a non-object body.
    }
    ctx.addIssue({ code: 'custom', message: 'Invalid JSON' })
    return z.NEVER
  }),
})

export function policyGroups(sources: PolicySources): string[] {
  return [...new Set(Object.values(sources.groups ?? {}).flat())]
    .filter((group) => group && group !== 'auto')
    .sort()
}

const nonBodyOperations = new Set([
  'set_header',
  'delete_header',
  'copy_header',
  'move_header',
  'pass_headers',
  'return_error',
])

function writesBody(policy: BodyPolicy): boolean {
  return Object.entries(policy.param_override ?? {}).some(
    ([key, value]) =>
      key !== 'operations' ||
      !Array.isArray(value) ||
      value.some((op) => !op || !nonBodyOperations.has(op.mode))
  )
}

export function fixedBodyConflicts(
  sources: PolicySources,
  draft: ParameterPolicyRelease
) {
  const modelWrites = writesBody(draft.model)
  const groups = new Set<string>()
  for (const rules of Object.values(draft.users ?? {})) {
    for (const policy of rules) {
      if (writesBody(policy)) groups.add(policy.routing_group)
    }
  }
  const conflicts: { id: string; fixed: boolean }[] = []
  for (const [id, channel] of Object.entries(draft.channels ?? {})) {
    const fixed = !!sources.fixed_body?.[id]
    const normalized = !!channel.normalized_pass_through
    const raw = !!sources.pass_through?.[id] && !normalized
    const publicWrite =
      modelWrites || sources.groups?.[id]?.some((group) => groups.has(group))
    if (
      (fixed && normalized) ||
      ((fixed || normalized || raw) && writesBody(channel)) ||
      (raw && publicWrite)
    ) {
      conflicts.push({ id, fixed })
    }
  }
  return conflicts
}

const displayFields = new Set([
  'temperature',
  'top_p',
  'top_k',
  'max_tokens',
  'max_completion_tokens',
  'max_output_tokens',
  'n',
  'stream',
  'seed',
  'size',
  'quality',
  'resolution',
  'seconds',
  'duration',
  'reasoning_effort',
  'reasoning.effort',
  'service_tier',
  'generationConfig.temperature',
  'verbosity',
  'min_p',
  'presence_penalty',
  'frequency_penalty',
])

// Presentation only. Never feed the redacted text back into the draft.
export function policyPreview(value: unknown): string {
  return JSON.stringify(
    value,
    function (this: Record<string, unknown>, key, field: unknown) {
      if (
        typeof field === 'string' &&
        (field.length > 512 ||
          /:\/\/|base64,|bearer |-----begin |\{api_key\}|\{client_header:|^sk-|^eyJ[^.]+\./i.test(
            field
          ))
      ) {
        return '[REDACTED]'
      }
      if (
        /^(?:authorization|api[_-]?key|token|password|secret|cookie|header_override|response_header_override|response_body_override)$/i.test(
          key
        )
      ) {
        return '[REDACTED]'
      }
      if (key === 'param_override' && field && typeof field === 'object') {
        return Object.fromEntries(
          Object.entries(field).map(([name, item]) => [
            name,
            name === 'operations' || displayFields.has(name)
              ? item
              : '[REDACTED]',
          ])
        )
      }
      if (key === 'value' && !displayFields.has(String(this.path))) {
        return '[REDACTED]'
      }
      if (
        (key === 'from' || key === 'to') &&
        (this.mode === 'replace' || this.mode === 'regex_replace')
      ) {
        return '[REDACTED]'
      }
      if (
        key === 'conditions' &&
        field &&
        typeof field === 'object' &&
        !Array.isArray(field)
      ) {
        return Object.fromEntries(
          Object.keys(field).map((name) => [name, '[REDACTED]'])
        )
      }
      return field
    },
    2
  )
}

export type PolicyTarget =
  | { scope: 'model' }
  | { scope: 'user'; userId: string; index: number }
  | { scope: 'channel'; channelId: string }

export function updateDraft(
  draft: ParameterPolicyRelease,
  target: PolicyTarget,
  patch: Partial<BodyPolicy> & { normalized_pass_through?: boolean }
): ParameterPolicyRelease {
  if (target.scope === 'model') {
    return { ...draft, model: { ...draft.model, ...patch } }
  }
  if (target.scope === 'channel') {
    const channels = {
      ...draft.channels,
      [target.channelId]: { ...draft.channels[target.channelId], ...patch },
    }
    return { ...draft, channels }
  }
  const records = draft.users[target.userId].map((item, index) =>
    index === target.index ? { ...item, ...patch } : item
  )
  return { ...draft, users: { ...draft.users, [target.userId]: records } }
}

export function resolvedRules(
  policy: BodyPolicy,
  model: string
): Record<string, ParameterCapability> {
  const resolved = resolveParameterCapabilities(
    policy.parameter_capabilities ?? {},
    model
  )
  return Object.fromEntries(
    Object.entries(resolved).map(([name, rule]) => [name, rule.capability])
  )
}

export function compareAdmission(
  draft: ParameterPolicyRelease,
  user: UserBodyPolicy
) {
  const model = resolvedRules(draft.model, draft.model.model)
  const overrides = resolvedRules(user, draft.model.model)
  return Object.keys({ ...model, ...overrides })
    .sort()
    .map((path) => {
      const original = model[path]
      const replacement = overrides[path]
      const removed = Object.keys(original ?? {}).filter(
        (key) =>
          replacement &&
          original[key as keyof ParameterCapability] !== undefined &&
          replacement[key as keyof ParameterCapability] === undefined
      )
      return { path, original, effective: replacement ?? original, removed }
    })
}

// Static hints only. Actual condition evaluation and request simulation are
// deliberately left to the server's policy compiler.
export function policyHints(policy: BodyPolicy, model: string) {
  const rules = resolvedRules(policy, model)
  const hints: { path: string; kind: 'selection' | 'required' | 'range' }[] = []
  const override = policy.param_override ?? {}
  const operations: Record<string, unknown>[] = Object.entries(override)
    .filter(([key]) => key !== 'operations')
    .map(([path, value]) => ({ mode: 'set', path, value }))
  if (Array.isArray(override.operations)) {
    operations.push(...override.operations)
  }
  for (const op of operations) {
    if (!op || typeof op.path !== 'string') continue
    const path = op.path
    const rule = rules[path]
    if (!rule) continue
    if (rule.participate_in_selection) hints.push({ path, kind: 'selection' })
    if (op.mode !== 'set') continue
    if (rule.required && op.keep_origin) hints.push({ path, kind: 'required' })
    const value = op.value
    if (
      rule.supported === false ||
      (typeof value === 'number' &&
        ((rule.max !== undefined && value > rule.max) ||
          (rule.min !== undefined && value < rule.min))) ||
      (rule.allowed_values?.length &&
        !rule.allowed_values.includes(String(value)))
    ) {
      hints.push({ path, kind: 'range' })
    }
  }
  return [
    ...new Map(
      hints.map((hint) => [`${hint.path}/${hint.kind}`, hint])
    ).values(),
  ]
}
