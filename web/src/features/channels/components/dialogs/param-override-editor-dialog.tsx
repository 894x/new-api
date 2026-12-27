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
  type DragEvent,
  type KeyboardEvent,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import {
  Braces,
  ChevronDown,
  ChevronUp,
  Copy,
  GitBranch,
  Pencil,
  ArrowRight,
  GripVertical,
  Layers,
  Plus,
  Search,
  Trash2,
} from '@/components/icons'
import { JsonCodeEditor } from '@/components/json-code-editor'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { Combobox } from '@/components/ui/combobox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Popover,
  PopoverTrigger,
  PopoverContent,
} from '@/components/ui/popover'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { TableCell, TableRow } from '@/components/ui/table'
import { TabsContent } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import { RESPONSE_BODY_MODES } from '../../lib/channel-form'
import {
  isMigratedVideoDelivery,
  policyActionOptions,
  policyModeAvailable,
  policyModes,
  validatePolicyOverride,
  type PolicyActionOptions,
} from '../../lib/policy-overrides'
import type { ParameterPolicyScope } from '../../types'
import {
  ParameterEditor,
  ParameterTable,
  ParameterPreview,
  type ParameterField,
  type ParameterNavigation,
} from './parameter-editor'
import { PolicyActionFields } from './policy-action-fields'
import { VideoDeliveryPreview } from './video-media-capability-fields'

// ---------------------------------------------------------------------------
// Types
// ---------------------------------------------------------------------------

type ParamOverrideCondition = {
  id: string
  path: string
  mode: string
  value_text: string
  value_path: string
  invert: boolean
  pass_missing_key: boolean
}

type ParamOverrideOperation = {
  migratedDelivery?: Record<string, unknown>
  policyOptions: PolicyActionOptions
  id: string
  description: string
  path: string
  mode: string
  from: string
  to: string
  value_text: string
  keep_origin: boolean
  logic: string
  conditions: ParamOverrideCondition[]
  prune_draft: PruneObjectsDraft | null
}

export type ParamOverrideEditorDialogProps = {
  navigation?: ParameterNavigation
  responseBody?: boolean
  policyScope?: ParameterPolicyScope
  open: boolean
  value: string
  onOpenChange: (open: boolean) => void
  onSave: (value: string) => void
}

// ---------------------------------------------------------------------------
// Constants
// ---------------------------------------------------------------------------

const OPERATION_MODE_OPTIONS = [
  { label: 'Clamp to range', value: 'clamp' },
  { label: 'Drop invalid values', value: 'drop_invalid' },
  { label: 'Convert media', value: 'convert_media' },
  { label: 'Set Field', value: 'set' },
  { label: 'Delete Field', value: 'delete' },
  { label: 'Append to End', value: 'append' },
  { label: 'Prepend to Start', value: 'prepend' },
  { label: 'Copy Field', value: 'copy' },
  { label: 'Copy Response Header to Field', value: 'copy_from_header' },
  { label: 'Move Field', value: 'move' },
  { label: 'String Replace', value: 'replace' },
  { label: 'Regex Replace', value: 'regex_replace' },
  { label: 'Trim Prefix', value: 'trim_prefix' },
  { label: 'Trim Suffix', value: 'trim_suffix' },
  { label: 'Ensure Prefix', value: 'ensure_prefix' },
  { label: 'Ensure Suffix', value: 'ensure_suffix' },
  { label: 'Trim Space', value: 'trim_space' },
  { label: 'To Lowercase', value: 'to_lower' },
  { label: 'To Uppercase', value: 'to_upper' },
  { label: 'Return Custom Error', value: 'return_error' },
  { label: 'Prune Object Items', value: 'prune_objects' },
  { label: 'Pass Through Headers', value: 'pass_headers' },
  { label: 'Sync Fields', value: 'sync_fields' },
  { label: 'Set Request Header', value: 'set_header' },
  { label: 'Delete Request Header', value: 'delete_header' },
  { label: 'Copy Request Header', value: 'copy_header' },
  { label: 'Move Request Header', value: 'move_header' },
]

const OPERATION_MODE_VALUES = new Set(
  OPERATION_MODE_OPTIONS.map((o) => o.value)
)

const OPERATION_MODE_LABEL_MAP = OPERATION_MODE_OPTIONS.reduce<
  Record<string, string>
>((acc, item) => {
  acc[item.value] = item.label
  return acc
}, {})

const CONDITION_MODE_OPTIONS = [
  { label: 'In Set', value: 'in' },
  { label: 'Subset Of', value: 'subset' },
  { label: 'Exact Match', value: 'full' },
  { label: 'Prefix', value: 'prefix' },
  { label: 'Suffix', value: 'suffix' },
  { label: 'Contains', value: 'contains' },
  { label: 'Regex', value: 'regex' },
  { label: 'Greater Than', value: 'gt' },
  { label: 'Greater Than or Equal', value: 'gte' },
  { label: 'Less Than', value: 'lt' },
  { label: 'Less Than or Equal', value: 'lte' },
]

const CONDITION_MODE_VALUES = new Set(
  CONDITION_MODE_OPTIONS.map((o) => o.value)
)

const MODE_META: Record<
  string,
  {
    path?: boolean
    pathOptional?: boolean
    value?: boolean
    from?: boolean
    to?: boolean
    keepOrigin?: boolean
    pathAlias?: boolean
  }
> = {
  delete: { path: true },
  clamp: { path: true },
  drop_invalid: { path: true },
  convert_media: { path: true },
  set: { path: true, value: true, keepOrigin: true },
  append: { path: true, value: true, keepOrigin: true },
  prepend: { path: true, value: true, keepOrigin: true },
  copy: { from: true, to: true },
  copy_from_header: { path: true, from: true, keepOrigin: true },
  move: { from: true, to: true },
  replace: { path: true, from: true, to: false },
  regex_replace: { path: true, from: true, to: false },
  trim_prefix: { path: true, value: true },
  trim_suffix: { path: true, value: true },
  ensure_prefix: { path: true, value: true },
  ensure_suffix: { path: true, value: true },
  trim_space: { path: true },
  to_lower: { path: true },
  to_upper: { path: true },
  return_error: { value: true },
  prune_objects: { pathOptional: true, value: true },
  pass_headers: { value: true, keepOrigin: true },
  sync_fields: { from: true, to: true },
  set_header: { path: true, value: true, keepOrigin: true },
  delete_header: { path: true },
  copy_header: { from: true, to: true, keepOrigin: true, pathAlias: true },
  move_header: { from: true, to: true, keepOrigin: true, pathAlias: true },
}

const VALUE_REQUIRED_MODES = new Set([
  'trim_prefix',
  'trim_suffix',
  'ensure_prefix',
  'ensure_suffix',
  'set_header',
  'return_error',
  'prune_objects',
  'pass_headers',
])

const FROM_REQUIRED_MODES = new Set([
  'copy',
  'copy_from_header',
  'move',
  'replace',
  'regex_replace',
  'copy_header',
  'move_header',
  'sync_fields',
])

const TO_REQUIRED_MODES = new Set([
  'copy',
  'move',
  'copy_header',
  'move_header',
  'sync_fields',
])

const MODE_DESCRIPTIONS: Record<string, string> = {
  set: 'Write value to the target field',
  delete: 'Remove the target field',
  append: 'Append value to array / string / object end',
  prepend: 'Prepend value to array / string / object start',
  copy: 'Copy source field to target field',
  move: 'Move source field to target field',
  replace: 'Do string replacement in the target field',
  regex_replace: 'Do regex replacement in the target field',
  trim_prefix: 'Remove string prefix',
  trim_suffix: 'Remove string suffix',
  ensure_prefix: 'Ensure the string has a specified prefix',
  ensure_suffix: 'Ensure the string has a specified suffix',
  trim_space: 'Trim leading/trailing whitespace',
  to_lower: 'Convert string to lowercase',
  to_upper: 'Convert string to uppercase',
  return_error: 'Return a custom error immediately',
  prune_objects: 'Prune object items by conditions',
  pass_headers: 'Pass specified request headers to upstream',
  sync_fields: 'Auto-fill when one field exists and another is missing',
  set_header:
    'Set runtime request header: override entire value, or manipulate comma-separated tokens',
  delete_header: 'Delete a runtime request header',
  copy_header: 'Copy a request header',
  move_header: 'Move a request header',
}

const SYNC_TARGET_TYPE_OPTIONS = [
  { label: 'Request Body Field', value: 'json' },
  { label: 'Request Header Field', value: 'header' },
]

// Templates

const LEGACY_TEMPLATE = { temperature: 0, max_tokens: 1000 }

const OPERATION_TEMPLATE = {
  operations: [
    {
      description: 'Set default temperature for openai/* models.',
      path: 'temperature',
      mode: 'set',
      value: 0.7,
      conditions: [{ path: 'model', mode: 'prefix', value: 'openai/' }],
      logic: 'AND',
    },
  ],
}

const HEADER_PASSTHROUGH_TEMPLATE = {
  operations: [
    {
      description: 'Pass through X-Request-Id header to upstream.',
      mode: 'pass_headers',
      value: ['X-Request-Id'],
      keep_origin: true,
    },
  ],
}

const GEMINI_IMAGE_4K_TEMPLATE = {
  operations: [
    {
      description:
        'Set imageSize to 4K when model contains gemini/image and ends with 4k.',
      mode: 'set',
      path: 'generationConfig.imageConfig.imageSize',
      value: '4K',
      conditions: [
        { path: 'original_model', mode: 'contains', value: 'gemini' },
        { path: 'original_model', mode: 'contains', value: 'image' },
        { path: 'original_model', mode: 'suffix', value: '4k' },
      ],
      logic: 'AND',
    },
  ],
}

// Keep in sync with upstream Codex request headers:
// https://github.com/openai/codex/commit/7c7b4861d88960f7e3bd5b7f30f8351be666dd84
// https://github.com/openai/codex/commit/14df0e8833aad0d6d78287954b61ffac67af936c
// https://github.com/openai/codex/commit/ebdd8795e924a8149b616e46ca2ed7848c207a4b
const CODEX_CLI_HEADER_PASSTHROUGH_HEADERS = [
  'Originator',
  'Session_id',
  'Thread_id',
  'Session-Id',
  'Thread-Id',
  'X-Client-Request-Id',
  'User-Agent',
  'X-Codex-Beta-Features',
  'X-Codex-Turn-State',
  'X-Codex-Turn-Metadata',
  'X-Codex-Window-Id',
  'X-Codex-Parent-Thread-Id',
  // 'X-Codex-Installation-Id',
  'X-OpenAI-Subagent',
  'X-OpenAI-Memgen-Request',
  // 'X-OAI-Attestation',
  'X-ResponsesAPI-Include-Timing-Metrics',
  'X-OpenAI-Internal-Codex-Responses-Lite',
]

const CLAUDE_CLI_HEADER_PASSTHROUGH_HEADERS = [
  'X-Stainless-Arch',
  'X-Stainless-Lang',
  'X-Stainless-Os',
  'X-Stainless-Package-Version',
  'X-Stainless-Retry-Count',
  'X-Stainless-Runtime',
  'X-Stainless-Runtime-Version',
  'X-Stainless-Timeout',
  'User-Agent',
  'X-App',
  'Anthropic-Beta',
  'Anthropic-Dangerous-Direct-Browser-Access',
  'Anthropic-Version',
]

const buildPassHeadersTemplate = (headers: string[]) => ({
  operations: [
    { mode: 'pass_headers', value: [...headers], keep_origin: true },
  ],
})

const CODEX_CLI_HEADER_PASSTHROUGH_TEMPLATE = {
  operations: [
    {
      mode: 'pass_headers',
      value: [...CODEX_CLI_HEADER_PASSTHROUGH_HEADERS],
      keep_origin: true,
    },
  ],
}
const CLAUDE_CLI_HEADER_PASSTHROUGH_TEMPLATE = buildPassHeadersTemplate(
  CLAUDE_CLI_HEADER_PASSTHROUGH_HEADERS
)

const AWS_BEDROCK_ANTHROPIC_COMPAT_TEMPLATE = {
  operations: [
    {
      description:
        'Normalize anthropic-beta header tokens for Bedrock compatibility.',
      mode: 'set_header',
      path: 'anthropic-beta',
      value: {
        'advanced-tool-use-2025-11-20': 'tool-search-tool-2025-10-19',
        bash_20241022: null,
        bash_20250124: null,
        'code-execution-2025-08-25': null,
        'compact-2026-01-12': 'compact-2026-01-12',
        'computer-use-2025-01-24': 'computer-use-2025-01-24',
        'computer-use-2025-11-24': 'computer-use-2025-11-24',
        'context-1m-2025-08-07': 'context-1m-2025-08-07',
        'context-management-2025-06-27': 'context-management-2025-06-27',
        'effort-2025-11-24': null,
        'fast-mode-2026-02-01': null,
        'files-api-2025-04-14': null,
        'fine-grained-tool-streaming-2025-05-14': null,
        'interleaved-thinking-2025-05-14': 'interleaved-thinking-2025-05-14',
        'mcp-client-2025-11-20': null,
        'mcp-client-2025-04-04': null,
        'mcp-servers-2025-12-04': null,
        'output-128k-2025-02-19': null,
        'structured-output-2024-03-01': null,
        'prompt-caching-scope-2026-01-05': null,
        'skills-2025-10-02': null,
        'structured-outputs-2025-11-13': null,
        text_editor_20241022: null,
        text_editor_20250124: null,
        'token-efficient-tools-2025-02-19': null,
        'tool-search-tool-2025-10-19': 'tool-search-tool-2025-10-19',
        'web-fetch-2025-09-10': null,
        'web-search-2025-03-05': null,
        'oauth-2025-04-20': null,
      },
    },
    {
      description:
        'Remove all tools[*].custom.input_examples before upstream relay.',
      mode: 'delete',
      path: 'tools.*.custom.input_examples',
    },
  ],
}

type TemplatePresetConfig = {
  label: string
  kind: 'operations' | 'legacy'
  payload: Record<string, unknown>
}

const RESPONSE_TEMPLATES: Record<string, TemplatePresetConfig> = {
  operations_default: {
    label: 'New Format Template',
    kind: 'operations',
    payload: { operations: [{ mode: 'delete', path: 'system_fingerprint' }] },
  },
  legacy_default: {
    label: 'Legacy Format Template',
    kind: 'legacy',
    payload: { model: 'public-model' },
  },
}

const TEMPLATE_PRESET_CONFIG: Record<string, TemplatePresetConfig> = {
  operations_default: {
    label: 'New Format Template',
    kind: 'operations',
    payload: OPERATION_TEMPLATE,
  },
  legacy_default: {
    label: 'Legacy Format Template',
    kind: 'legacy',
    payload: LEGACY_TEMPLATE,
  },
  pass_headers_auth: {
    label: 'Header Passthrough (X-Request-Id)',
    kind: 'operations',
    payload: HEADER_PASSTHROUGH_TEMPLATE,
  },
  gemini_image_4k: {
    label: 'Gemini Image 4K',
    kind: 'operations',
    payload: GEMINI_IMAGE_4K_TEMPLATE,
  },
  claude_cli_headers_passthrough: {
    label: 'Claude CLI Header Passthrough',
    kind: 'operations',
    payload: CLAUDE_CLI_HEADER_PASSTHROUGH_TEMPLATE,
  },
  codex_cli_headers_passthrough: {
    label: 'Codex CLI Header Passthrough',
    kind: 'operations',
    payload: CODEX_CLI_HEADER_PASSTHROUGH_TEMPLATE,
  },
  aws_bedrock_anthropic_beta_override: {
    label: 'AWS Bedrock Claude Compat',
    kind: 'operations',
    payload: AWS_BEDROCK_ANTHROPIC_COMPAT_TEMPLATE,
  },
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

let localIdSeed = 0
const nextLocalId = () => `po_${Date.now()}_${localIdSeed++}`

const toValueText = (value: unknown): string => {
  if (value === undefined) return ''
  if (typeof value === 'string' && parseLooseValue(value) === value) {
    return value
  }
  try {
    return JSON.stringify(value)
  } catch {
    return String(value)
  }
}

const parseLooseValue = (valueText: string): unknown => {
  const raw = String(valueText ?? '').trim()
  if (raw === '') return ''
  try {
    return JSON.parse(raw)
  } catch {
    return raw
  }
}

const parseConditionValue = (
  condition: Pick<ParamOverrideCondition, 'mode' | 'value_text'>
): unknown => {
  // Regex patterns are literal strings, even when they look like JSON values.
  if (condition.mode === 'regex') return condition.value_text
  return parseLooseValue(condition.value_text)
}

const verifyJSON = (text: string): boolean => {
  try {
    JSON.parse(text)
    return true
  } catch {
    return false
  }
}

const normalizeCondition = (
  condition: Record<string, unknown> = {}
): ParamOverrideCondition => ({
  id: nextLocalId(),
  path: typeof condition.path === 'string' ? condition.path : '',
  mode: CONDITION_MODE_VALUES.has(condition.mode as string)
    ? (condition.mode as string)
    : 'full',
  value_text:
    condition.mode === 'regex' && typeof condition.value === 'string'
      ? condition.value
      : toValueText(condition.value),
  value_path:
    typeof condition.value_path === 'string' ? condition.value_path : '',
  invert: condition.invert === true,
  pass_missing_key: condition.pass_missing_key === true,
})

const createDefaultCondition = (): ParamOverrideCondition =>
  normalizeCondition({})

const normalizeOperation = (
  operation: Record<string, unknown> = {}
): ParamOverrideOperation => ({
  id: nextLocalId(),
  migratedDelivery: isMigratedVideoDelivery(operation) ? operation : undefined,
  policyOptions: policyActionOptions(operation),
  description:
    typeof operation.description === 'string' ? operation.description : '',
  path: typeof operation.path === 'string' ? operation.path : '',
  mode: OPERATION_MODE_VALUES.has(operation.mode as string)
    ? (operation.mode as string)
    : 'set',
  value_text: toValueText(operation.value),
  prune_draft:
    operation.mode === 'prune_objects'
      ? parsePruneObjectsDraft(toValueText(operation.value))
      : null,
  keep_origin: operation.keep_origin === true,
  from: typeof operation.from === 'string' ? operation.from : '',
  to: typeof operation.to === 'string' ? operation.to : '',
  logic: String(operation.logic || 'OR').toUpperCase() === 'AND' ? 'AND' : 'OR',
  conditions: Array.isArray(operation.conditions)
    ? (operation.conditions as Record<string, unknown>[]).map(
        normalizeCondition
      )
    : [],
})

const createDefaultOperation = (): ParamOverrideOperation =>
  normalizeOperation({ mode: 'set' })

const reorderOperations = (
  ops: ParamOverrideOperation[],
  sourceId: string,
  targetId: string,
  position: 'before' | 'after' = 'before'
): ParamOverrideOperation[] => {
  if (!sourceId || !targetId || sourceId === targetId) return ops
  const srcIdx = ops.findIndex((o) => o.id === sourceId)
  if (srcIdx < 0) return ops
  const next = [...ops]
  const [moved] = next.splice(srcIdx, 1)
  let insertIdx = next.findIndex((o) => o.id === targetId)
  if (insertIdx < 0) return ops
  if (position === 'after') insertIdx += 1
  next.splice(insertIdx, 0, moved)
  return next
}

const isOperationBlank = (operation: ParamOverrideOperation): boolean => {
  const hasCondition = operation.conditions.some(
    (c) =>
      c.path.trim() ||
      c.value_text.trim() ||
      c.value_path.trim() ||
      c.mode !== 'full' ||
      c.invert ||
      c.pass_missing_key
  )
  return (
    operation.mode === 'set' &&
    !operation.path.trim() &&
    !operation.from.trim() &&
    !operation.to.trim() &&
    operation.value_text.trim() === '' &&
    !operation.keep_origin &&
    !hasCondition
  )
}

function operationLabel(mode: string, scope?: ParameterPolicyScope): string {
  if (scope && scope !== 'channel' && mode === 'convert_media') {
    return 'Convert audio'
  }
  if (scope && mode === 'copy_from_header') {
    return 'Copy request header to field'
  }
  return OPERATION_MODE_LABEL_MAP[mode] || mode
}

export function OperationBadge(props: {
  mode: string
  label?: string
  scope?: ParameterPolicyScope
}) {
  const { t } = useTranslation()
  const label = props.label ?? t(operationLabel(props.mode, props.scope))
  let Tag = Pencil
  if (props.mode.startsWith('delete') || props.mode === 'remove') Tag = Trash2
  if (props.mode.startsWith('copy') || props.mode === 'from_body') Tag = Copy
  if (props.mode.startsWith('move') || props.mode === 'pass') Tag = ArrowRight
  if (props.mode === 'json') Tag = Braces
  if (props.mode === 'append' || props.mode === 'prepend') Tag = Plus
  return (
    <span
      className={cn(
        'inline-flex max-w-full items-center gap-1 rounded-md px-1.5 py-0.5 align-middle',
        getModeTagTailwind(props.mode)
      )}
      title={label}
    >
      <Tag className='size-3.5 shrink-0' />
      <span className='truncate'>{label}</span>
    </span>
  )
}

const getOperationSummary = (
  operation: ParamOverrideOperation,
  index: number,
  modeLabel: string
): string => {
  const mode = operation.mode || 'set'
  if (mode === 'sync_fields') {
    const from = operation.from.trim()
    const to = operation.to.trim()
    return `${index + 1}. ${modeLabel} · ${from || to || '-'}`
  }
  const path = operation.path.trim()
  const from = operation.from.trim()
  const to = operation.to.trim()
  return `${index + 1}. ${modeLabel} · ${path || from || to || '-'}`
}

const getModeTagTailwind = (mode: string): string => {
  if (mode.startsWith('delete') || mode === 'remove') {
    return 'bg-rose-500/10 text-rose-700 dark:text-rose-300'
  }
  if (mode === 'set') return 'bg-blue-500/10 text-blue-700 dark:text-blue-300'
  if (mode === 'append' || mode === 'prepend') {
    return 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
  }
  if (mode === 'move') {
    return 'bg-amber-500/10 text-amber-700 dark:text-amber-300'
  }
  if (mode === 'copy' || mode === 'from_body') {
    return 'bg-purple-500/10 text-purple-700 dark:text-purple-300'
  }
  if (mode.includes('header') || mode === 'pass') {
    return 'bg-cyan-500/15 text-cyan-700 dark:text-cyan-300 border-cyan-500/20'
  }
  if (mode.includes('replace') || mode.includes('trim')) {
    return 'bg-violet-500/15 text-violet-700 dark:text-violet-300 border-violet-500/20'
  }
  if (mode.includes('copy') || mode.includes('move')) {
    return 'bg-blue-500/15 text-blue-700 dark:text-blue-300 border-blue-500/20'
  }
  if (mode.includes('error') || mode.includes('prune')) {
    return 'bg-red-500/15 text-red-700 dark:text-red-300 border-red-500/20'
  }
  if (mode.includes('sync')) {
    return 'bg-green-500/15 text-green-700 dark:text-green-300 border-green-500/20'
  }
  return 'bg-muted text-muted-foreground'
}

const getModePathLabel = (mode: string): string => {
  if (mode === 'set_header' || mode === 'delete_header') return 'Header Name'
  if (mode === 'prune_objects') return 'Target Path (optional)'
  return 'Target Field Path'
}

const getModePathPlaceholder = (
  mode: string,
  scope?: ParameterPolicyScope
): string => {
  if (scope && mode === 'set_header') return 'X-Feature'
  if (scope && mode === 'convert_media') {
    return scope === 'channel'
      ? 'messages.*.content.*.image_url'
      : 'messages.*.content.*.input_audio'
  }
  if (mode === 'set_header') return 'Authorization'
  if (mode === 'delete_header') return 'X-Debug-Mode'
  if (mode === 'prune_objects') return 'messages'
  return 'temperature'
}

const getModeFromLabel = (mode: string): string => {
  if (mode === 'copy_from_header') return 'Source Header'
  if (mode === 'replace') return 'Match Text'
  if (mode === 'regex_replace') return 'Regex Pattern'
  if (mode === 'copy_header' || mode === 'move_header') return 'Source Header'
  return 'Source Field'
}

const getModeFromPlaceholder = (mode: string): string => {
  if (mode === 'replace') return 'openai/'
  if (mode === 'regex_replace') return '^gpt-'
  if (mode === 'copy_from_header') return 'X-Region'
  if (mode === 'copy_header' || mode === 'move_header') return 'Authorization'
  return 'model'
}

const getModeToLabel = (mode: string): string => {
  if (mode === 'replace' || mode === 'regex_replace') return 'Replace With'
  if (mode === 'copy_header' || mode === 'move_header') return 'Target Header'
  return 'Target Field'
}

const getModeToPlaceholder = (mode: string): string => {
  if (mode === 'replace') return '(leave empty to delete)'
  if (mode === 'regex_replace') return 'openai/gpt-'
  if (mode === 'copy_header' || mode === 'move_header') return 'X-Upstream-Auth'
  return 'original_model'
}

const getModeValueLabel = (mode: string): string => {
  if (mode === 'set_header') {
    return 'Header Value (supports string or JSON mapping)'
  }
  if (mode === 'pass_headers') {
    return 'Pass-through Headers (comma-separated or JSON array)'
  }
  if (
    mode === 'trim_prefix' ||
    mode === 'trim_suffix' ||
    mode === 'ensure_prefix' ||
    mode === 'ensure_suffix'
  ) {
    return 'Prefix/Suffix Text'
  }
  if (mode === 'prune_objects') return 'Prune Rule (string or JSON object)'
  return 'Value (supports JSON or plain text)'
}

const getModeValuePlaceholder = (
  mode: string,
  scope?: ParameterPolicyScope
): string => {
  if (scope && mode === 'set_header') return 'enabled'
  if (scope && mode === 'pass_headers') return 'User-Agent, X-Request-Id'
  if (mode === 'set_header') return 'Bearer sk-xxx'
  if (mode === 'pass_headers') return 'Authorization, X-Request-Id'
  if (
    mode === 'trim_prefix' ||
    mode === 'trim_suffix' ||
    mode === 'ensure_prefix' ||
    mode === 'ensure_suffix'
  ) {
    return 'openai/'
  }
  if (mode === 'prune_objects') return '{"type":"redacted_thinking"}'
  return '0.7'
}

const parseSyncTargetSpec = (spec: string): { type: string; key: string } => {
  const raw = String(spec ?? '').trim()
  if (!raw) return { type: 'json', key: '' }
  const idx = raw.indexOf(':')
  if (idx < 0) return { type: 'json', key: raw }
  const prefix = raw.slice(0, idx).trim().toLowerCase()
  const key = raw.slice(idx + 1).trim()
  return prefix === 'header' ? { type: 'header', key } : { type: 'json', key }
}

const buildSyncTargetSpec = (type: string, key: string): string => {
  const normalizedType = type === 'header' ? 'header' : 'json'
  const normalizedKey = String(key ?? '').trim()
  if (!normalizedKey) return ''
  return `${normalizedType}:${normalizedKey}`
}

// return_error helpers

type ReturnErrorDraft = {
  message: string
  statusCode: number
  code: string
  type: string
  skipRetry: boolean
  simpleMode: boolean
}

const parseReturnErrorDraft = (valueText: string): ReturnErrorDraft => {
  const defaults: ReturnErrorDraft = {
    message: '',
    statusCode: 400,
    code: '',
    type: '',
    skipRetry: true,
    simpleMode: true,
  }
  const raw = String(valueText ?? '').trim()
  if (!raw) return defaults
  try {
    const parsed = JSON.parse(raw) as Record<string, unknown>
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
      const statusRaw =
        parsed.status_code !== undefined ? parsed.status_code : parsed.status
      const statusValue = Number(statusRaw)
      return {
        ...defaults,
        message: String(
          (parsed.message as string) || (parsed.msg as string) || ''
        ).trim(),
        statusCode:
          Number.isInteger(statusValue) &&
          statusValue >= 100 &&
          statusValue <= 599
            ? statusValue
            : 400,
        code: String((parsed.code as string) || '').trim(),
        type: String((parsed.type as string) || '').trim(),
        skipRetry: parsed.skip_retry !== false,
        simpleMode: false,
      }
    }
  } catch {
    /* treat as plain text */
  }
  return { ...defaults, message: raw, simpleMode: true }
}

const buildReturnErrorValueText = (
  draft: Partial<ReturnErrorDraft>
): string => {
  const message = String(draft.message || '').trim()
  if (draft.simpleMode) return message
  const statusCode = Number(draft.statusCode)
  const payload: Record<string, unknown> = {
    message,
    status_code:
      Number.isInteger(statusCode) && statusCode >= 100 && statusCode <= 599
        ? statusCode
        : 400,
  }
  const code = String(draft.code || '').trim()
  const type = String(draft.type || '').trim()
  if (code) payload.code = code
  if (type) payload.type = type
  if (draft.skipRetry === false) payload.skip_retry = false
  return JSON.stringify(payload)
}

// prune_objects helpers

type PruneRule = ParamOverrideCondition

type PruneObjectsDraft = {
  simpleMode: boolean
  typeText: string
  logic: string
  recursive: boolean
  rules: PruneRule[]
}

const parsePruneObjectsDraft = (valueText: string): PruneObjectsDraft => {
  const defaults: PruneObjectsDraft = {
    simpleMode: true,
    typeText: '',
    logic: 'AND',
    recursive: true,
    rules: [],
  }
  const raw = String(valueText ?? '').trim()
  if (!raw) return defaults
  try {
    const parsed = JSON.parse(raw)
    if (typeof parsed === 'string') {
      return { ...defaults, typeText: parsed.trim() }
    }
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
      const rules: PruneRule[] = []
      if (
        parsed.where &&
        typeof parsed.where === 'object' &&
        !Array.isArray(parsed.where)
      ) {
        for (const [path, value] of Object.entries(
          parsed.where as Record<string, unknown>
        )) {
          rules.push(normalizeCondition({ path, mode: 'full', value }))
        }
      }
      if (Array.isArray(parsed.conditions)) {
        for (const item of parsed.conditions) {
          if (item && typeof item === 'object') {
            rules.push(normalizeCondition(item))
          }
        }
      } else if (
        parsed.conditions &&
        typeof parsed.conditions === 'object' &&
        !Array.isArray(parsed.conditions)
      ) {
        for (const [path, value] of Object.entries(
          parsed.conditions as Record<string, unknown>
        )) {
          rules.push(normalizeCondition({ path, mode: 'full', value }))
        }
      }
      const typeText =
        parsed.type === undefined ? '' : String(parsed.type).trim()
      const logic =
        String(parsed.logic || 'AND').toUpperCase() === 'OR' ? 'OR' : 'AND'
      const recursive = parsed.recursive !== false
      const hasAdvancedFields =
        parsed.logic !== undefined ||
        parsed.recursive !== undefined ||
        parsed.where !== undefined ||
        parsed.conditions !== undefined
      return {
        ...defaults,
        simpleMode: !hasAdvancedFields,
        typeText,
        logic,
        recursive,
        // Rules are reconstructed from JSON on each edit. Stable positions let
        // updates and removals identify the same rule in the reconstructed draft.
        rules: rules.map((rule, index) => ({
          ...rule,
          id: `prune-rule-${index}`,
        })),
      }
    }
    return { ...defaults, typeText: String(parsed ?? '').trim() }
  } catch {
    return { ...defaults, typeText: raw }
  }
}

const buildPruneObjectsValueText = (draft: PruneObjectsDraft): string => {
  const typeText = String(draft.typeText || '').trim()
  if (draft.simpleMode) return typeText
  const payload: Record<string, unknown> = {}
  if (typeText) payload.type = typeText
  if (String(draft.logic || 'AND').toUpperCase() === 'OR') payload.logic = 'OR'
  if (draft.recursive === false) payload.recursive = false
  const conditions = (draft.rules || [])
    .filter((rule) => String(rule.path || '').trim())
    .map((rule) => {
      const conditionPayload: Record<string, unknown> = {
        path: String(rule.path || '').trim(),
        mode: CONDITION_MODE_VALUES.has(rule.mode) ? rule.mode : 'full',
      }
      if (rule.value_path.trim()) {
        conditionPayload.value_path = rule.value_path.trim()
      } else if (rule.mode === 'regex' || rule.value_text.trim() !== '') {
        conditionPayload.value = parseConditionValue(rule)
      }
      if (rule.invert) conditionPayload.invert = true
      if (rule.pass_missing_key) conditionPayload.pass_missing_key = true
      return conditionPayload
    })
  if (conditions.length > 0) payload.conditions = conditions
  if (!payload.type && !payload.conditions) {
    return JSON.stringify({ logic: 'AND' })
  }
  return JSON.stringify(payload)
}

// pass_headers helpers

const parsePassHeaderNames = (rawValue: unknown): string[] => {
  if (Array.isArray(rawValue)) {
    return rawValue.map((i) => String(i ?? '').trim()).filter(Boolean)
  }
  if (rawValue && typeof rawValue === 'object') {
    const obj = rawValue as Record<string, unknown>
    if (Array.isArray(obj.headers)) {
      return obj.headers.map((i) => String(i ?? '').trim()).filter(Boolean)
    }
    if (obj.header !== undefined) {
      const single = String(obj.header ?? '').trim()
      return single ? [single] : []
    }
    return []
  }
  if (typeof rawValue === 'string') {
    return rawValue
      .split(',')
      .map((i) => i.trim())
      .filter(Boolean)
  }
  return []
}

// Condition payload builder
const buildConditionPayload = (
  condition: ParamOverrideCondition
): Record<string, unknown> | null => {
  const path = condition.path.trim()
  if (!path) return null
  const payload: Record<string, unknown> = {
    path,
    mode: condition.mode || 'full',
  }
  if (condition.value_path.trim()) {
    payload.value_path = condition.value_path.trim()
  } else {
    payload.value = parseConditionValue(condition)
  }
  if (condition.invert) payload.invert = true
  if (condition.pass_missing_key) payload.pass_missing_key = true
  return payload
}

// Validation

const validateOperations = (
  operations: ParamOverrideOperation[],
  t: (key: string, options?: Record<string, unknown>) => string
): string => {
  for (let i = 0; i < operations.length; i++) {
    const op = operations[i]
    const mode = op.mode || 'set'
    const meta = MODE_META[mode] || MODE_META.set
    const line = i + 1
    const pathValue = op.path.trim()
    const fromValue = op.from.trim()
    const toValue = op.to.trim()

    if (meta.path && !pathValue) {
      return t('Rule {{line}} is missing target path', { line })
    }
    if (FROM_REQUIRED_MODES.has(mode) && !fromValue) {
      if (!(meta.pathAlias && pathValue)) {
        return t('Rule {{line}} is missing source field', { line })
      }
    }
    if (TO_REQUIRED_MODES.has(mode) && !toValue) {
      if (!(meta.pathAlias && pathValue)) {
        return t('Rule {{line}} is missing target field', { line })
      }
    }
    if (VALUE_REQUIRED_MODES.has(mode) && op.value_text.trim() === '') {
      return t('Rule {{line}} is missing value', { line })
    }

    if (mode === 'return_error') {
      const raw = op.value_text.trim()
      if (!raw) return t('Rule {{line}} is missing value', { line })
      try {
        const parsed = JSON.parse(raw)
        if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
          if (
            !String((parsed as Record<string, unknown>).message || '').trim()
          ) {
            return t('Rule {{line}} return_error requires a message field', {
              line,
            })
          }
        }
      } catch {
        /* plain string is allowed */
      }
    }

    if (mode === 'prune_objects') {
      const raw = op.value_text.trim()
      const draft = op.prune_draft
      const hasDraftCondition =
        draft &&
        (draft.typeText.trim() ||
          (!draft.simpleMode && draft.rules.some((rule) => rule.path.trim())))
      const parsed = parseLooseValue(raw)
      // Imported object rules can explicitly match an empty type string.
      const hasExplicitType =
        parsed !== null &&
        typeof parsed === 'object' &&
        Object.hasOwn(parsed, 'type')
      if (!raw || (draft && !hasDraftCondition && !hasExplicitType)) {
        return t('Rule {{line}} prune_objects is missing conditions', { line })
      }
    }

    if (mode === 'pass_headers') {
      const raw = op.value_text.trim()
      if (!raw) {
        return t('Rule {{line}} pass_headers is missing header names', { line })
      }
      const parsed = parseLooseValue(raw)
      const headers = parsePassHeaderNames(parsed)
      if (headers.length === 0) {
        return t('Rule {{line}} pass_headers format is invalid', { line })
      }
    }
  }
  return ''
}

// Parse initial state

type EditorState = {
  editMode: 'visual' | 'json'
  visualMode: 'operations' | 'legacy'
  legacyValue: string
  operations: ParamOverrideOperation[]
  jsonText: string
  jsonError: string
}

// Keep mixed literal fields and shorthand conditions in the JSON editor.
// Converting them to visual rows would silently drop parts of the rule.
function canEditAsRows(
  parsed: Record<string, unknown>,
  policyScope?: ParameterPolicyScope
): boolean {
  return (
    Object.keys(parsed).length === 1 &&
    Array.isArray(parsed.operations) &&
    parsed.operations.every((op: unknown) => {
      if (!op || typeof op !== 'object' || !('mode' in op)) return false
      if (typeof op.mode !== 'string' || !OPERATION_MODE_VALUES.has(op.mode)) {
        return false
      }
      if (policyModes.has(op.mode) && !policyScope) return false
      if (policyScope) {
        if (!policyModeAvailable(op.mode, policyScope)) return false
        if (isMigratedVideoDelivery(op)) return policyScope === 'channel'
        const row = op as Record<string, unknown>
        if (row.target !== undefined && typeof row.target !== 'string') {
          return false
        }
        for (const field of [row.accepted_formats, row.allowed_values]) {
          if (
            field !== undefined &&
            (!Array.isArray(field) ||
              !field.every((item) => typeof item === 'string'))
          ) {
            return false
          }
        }
        if (
          typeof row.value === 'string' &&
          parseLooseValue(row.value) !== row.value
        ) {
          return false
        }
        // Keep unknown options and numeric-looking strings in raw JSON.
        const allowed = new Set([
          'mode',
          'description',
          'path',
          'from',
          'to',
          'value',
          'keep_origin',
          'conditions',
          'logic',
          ...Object.keys(policyActionOptions(row)),
        ])
        if (!Object.keys(row).every((key) => allowed.has(key))) {
          return false
        }
        if (
          Array.isArray(row.conditions) &&
          row.conditions.some(
            (condition) =>
              condition &&
              typeof condition.value === 'string' &&
              condition.mode !== 'regex' &&
              parseLooseValue(condition.value) !== condition.value
          )
        ) {
          return false
        }
      }
      if (!('conditions' in op)) return true
      return (
        Array.isArray(op.conditions) &&
        op.conditions.every(
          (condition: unknown) => condition && typeof condition === 'object'
        )
      )
    })
  )
}

const parseInitialState = (
  rawValue: string,
  policyScope?: ParameterPolicyScope
): EditorState => {
  const text = typeof rawValue === 'string' ? rawValue : ''
  const trimmed = text.trim()
  if (!trimmed) {
    return {
      editMode: 'visual',
      visualMode: 'operations',
      legacyValue: '',
      operations: [createDefaultOperation()],
      jsonText: '',
      jsonError: '',
    }
  }

  if (!verifyJSON(trimmed)) {
    return {
      editMode: 'json',
      visualMode: 'operations',
      legacyValue: '',
      operations: [createDefaultOperation()],
      jsonText: text,
      jsonError: 'Invalid JSON format',
    }
  }

  const parsed = JSON.parse(trimmed) as Record<string, unknown>
  if (
    parsed &&
    typeof parsed === 'object' &&
    !Array.isArray(parsed) &&
    Object.keys(parsed).length === 0
  ) {
    return parseInitialState('', policyScope)
  }
  const pretty = JSON.stringify(parsed, null, 2)

  if (
    parsed &&
    typeof parsed === 'object' &&
    !Array.isArray(parsed) &&
    canEditAsRows(parsed, policyScope)
  ) {
    return {
      editMode: 'visual',
      visualMode: 'operations',
      legacyValue: '',
      operations:
        (parsed.operations as Record<string, unknown>[]).length > 0
          ? (parsed.operations as Record<string, unknown>[]).map(
              normalizeOperation
            )
          : [createDefaultOperation()],
      jsonText: pretty,
      jsonError: '',
    }
  }

  if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
    return {
      editMode: 'visual',
      visualMode: 'legacy',
      legacyValue: pretty,
      operations: [createDefaultOperation()],
      jsonText: pretty,
      jsonError: '',
    }
  }

  return {
    editMode: 'json',
    visualMode: 'operations',
    legacyValue: '',
    operations: [createDefaultOperation()],
    jsonText: pretty,
    jsonError: '',
  }
}

function buildOperationPayload(operation: ParamOverrideOperation) {
  // Migrated delivery rules may include shorthand predicates and explicit
  // false values. Keep their wire form intact while other rows are edited.
  if (operation.migratedDelivery) return operation.migratedDelivery
  const mode = operation.mode || 'set'
  const meta = MODE_META[mode] || MODE_META.set
  const descriptionValue = String(operation.description || '').trim()
  const pathValue = operation.path.trim()
  const fromValue = operation.from.trim()
  const toValue = operation.to.trim()
  const payload: Record<string, unknown> = { mode }
  if (policyModes.has(mode)) {
    Object.assign(payload, operation.policyOptions)
  }
  if (descriptionValue) payload.description = descriptionValue
  if (meta.path) payload.path = pathValue
  if (meta.pathOptional && pathValue) payload.path = pathValue
  if (meta.value) payload.value = parseLooseValue(operation.value_text)
  if (meta.keepOrigin && operation.keep_origin) payload.keep_origin = true
  if (meta.from) payload.from = fromValue
  if (!meta.to && operation.to.trim()) payload.to = toValue
  if (meta.to) payload.to = toValue
  if (meta.pathAlias) {
    if (!payload.from && pathValue) payload.from = pathValue
    if (!payload.to && pathValue) payload.to = pathValue
  }
  const conditions = operation.conditions
    .map(buildConditionPayload)
    .filter(Boolean)
  if (conditions.length > 0) {
    payload.conditions = conditions
    payload.logic = operation.logic === 'AND' ? 'AND' : 'OR'
  }
  return payload
}

// Build operations JSON

const buildOperationsJson = (
  sourceOperations: ParamOverrideOperation[],
  options: { validate: boolean },
  t: (key: string, options?: Record<string, unknown>) => string
): string => {
  const filteredOps = sourceOperations.filter((o) => !isOperationBlank(o))
  if (filteredOps.length === 0) return ''

  if (options.validate) {
    const message = validateOperations(filteredOps, t)
    if (message) throw new Error(message)
  }

  const payloadOps = filteredOps.map(buildOperationPayload)

  return JSON.stringify({ operations: payloadOps }, null, 2)
}

// ---------------------------------------------------------------------------
// Component
// ---------------------------------------------------------------------------

export function ParamOverrideEditorDialog(
  props: ParamOverrideEditorDialogProps
) {
  const { t } = useTranslation()

  const [editMode, setEditMode] = useState<'visual' | 'json'>('visual')
  const [visualMode, setVisualMode] = useState<'operations' | 'legacy'>(
    'operations'
  )
  const [legacyValue, setLegacyValue] = useState('')
  const [operations, setOperations] = useState<ParamOverrideOperation[]>([
    createDefaultOperation(),
  ])
  const [jsonText, setJsonText] = useState('')
  const [jsonError, setJsonError] = useState('')
  const [modeFilter, setModeFilter] = useState('all')
  const [operationSearch, setOperationSearch] = useState('')
  const [selectedOperationId, setSelectedOperationId] = useState('')
  const [expandedConditions, setExpandedConditions] = useState<
    Record<string, boolean>
  >({})
  const [draggedOperationId, setDraggedOperationId] = useState('')
  const [dragOverOperationId, setDragOverOperationId] = useState('')
  const [dragOverPosition, setDragOverPosition] = useState<'before' | 'after'>(
    'before'
  )
  const [templateOpen, setTemplateOpen] = useState(false)
  const [templatePresetKey, setTemplatePresetKey] =
    useState('operations_default')

  const initialOperations = useRef(operations)
  // Initialize state when dialog opens
  useEffect(() => {
    if (!props.open) return
    const state = parseInitialState(props.value, props.policyScope)
    setEditMode(state.editMode)
    setVisualMode(state.visualMode)
    setLegacyValue(state.legacyValue)
    initialOperations.current = state.operations
    setOperations(state.operations)
    setJsonText(state.jsonText)
    setJsonError(state.jsonError)
    setOperationSearch('')
    setModeFilter('all')
    const pick = props.navigation?.initialSelection
    const index = pick && 'index' in pick ? pick.index : 0
    setSelectedOperationId(
      state.operations[index]?.id ?? state.operations[0]?.id ?? ''
    )
    setExpandedConditions({})
    setDraggedOperationId('')
    setDragOverOperationId('')
    setDragOverPosition('before')
    if (state.visualMode === 'legacy') {
      setTemplatePresetKey('legacy_default')
    } else {
      setTemplatePresetKey('operations_default')
    }
  }, [
    props.open,
    props.value,
    props.policyScope,
    props.navigation?.initialSelection,
  ])

  const templates = props.responseBody
    ? RESPONSE_TEMPLATES
    : TEMPLATE_PRESET_CONFIG
  const templatePresetOptions = useMemo(
    () =>
      Object.entries(templates).map(([value, config]) => ({
        value,
        label: config.label,
      })),
    [templates]
  )

  const operationCount = useMemo(
    () => operations.filter((o) => !isOperationBlank(o)).length,
    [operations]
  )

  const filteredOperations = useMemo(() => {
    const keyword = operationSearch.trim().toLowerCase()
    return operations
      .map((operation, index) => ({ operation, index }))
      .filter(({ operation: op }) => {
        if (modeFilter !== 'all' && op.mode !== modeFilter) return false
        if (!keyword) return true
        const searchableText = [
          t(operationLabel(op.mode, props.policyScope)),
          op.description,
          op.mode,
          op.path,
          op.from,
          op.to,
          op.value_text,
        ]
          .filter(Boolean)
          .join(' ')
          .toLowerCase()
        return searchableText.includes(keyword)
      })
  }, [operationSearch, operations, modeFilter, props.policyScope, t])

  const selection =
    filteredOperations.find(
      (row) => row.operation.id === selectedOperationId
    ) ?? filteredOperations[0]
  const selectedOperation = selection?.operation
  const selectedOperationIndex = selection?.index ?? -1
  const returnErrorDraft = useMemo(() => {
    if (!selectedOperation || selectedOperation.mode !== 'return_error') {
      return null
    }
    return parseReturnErrorDraft(selectedOperation.value_text)
  }, [selectedOperation])

  const pruneObjectsDraft = selectedOperation?.prune_draft ?? null

  // ---------------------------------------------------------------------------
  // Operations
  // ---------------------------------------------------------------------------

  const updateOperation = useCallback(
    (operationId: string, patch: Partial<ParamOverrideOperation>) => {
      // Editing a matched field can otherwise replace the active row mid-keystroke.
      setSelectedOperationId(operationId)
      setOperationSearch('')
      if (patch.mode) setModeFilter('all')
      setOperations((prev) =>
        prev.map((op) => {
          if (op.id !== operationId) return op
          const next = { ...op, ...patch }
          if (next.mode !== op.mode) {
            next.policyOptions = patch.policyOptions ?? {}
          }
          if (next.mode !== op.mode || patch.value_text !== undefined) {
            next.prune_draft =
              next.mode === 'prune_objects'
                ? parsePruneObjectsDraft(next.value_text)
                : null
          }
          return next
        })
      )
    },
    []
  )

  const addOperation = useCallback(() => {
    setOperationSearch('')
    setModeFilter('all')
    const created = createDefaultOperation()
    setOperations((prev) => [...prev, created])
    setSelectedOperationId(created.id)
  }, [])

  const duplicateOperation = useCallback(
    (operationId: string) => {
      const index = operations.findIndex((op) => op.id === operationId)
      if (index < 0) return
      const copy = structuredClone(operations[index])
      copy.id = nextLocalId()
      for (const condition of copy.conditions) condition.id = nextLocalId()
      for (const rule of copy.prune_draft?.rules ?? []) rule.id = nextLocalId()
      const next = [...operations]
      next.splice(index + 1, 0, copy)
      setOperations(next)
      setSelectedOperationId(copy.id)
    },
    [operations]
  )

  const removeOperation = useCallback((operationId: string) => {
    setOperationSearch('')
    setModeFilter('all')
    setOperations((prev) => {
      if (prev.length <= 1) return [createDefaultOperation()]
      return prev.filter((o) => o.id !== operationId)
    })
  }, [])

  // Conditions
  const addCondition = useCallback((operationId: string) => {
    const created = createDefaultCondition()
    setOperations((prev) =>
      prev.map((op) =>
        op.id === operationId
          ? { ...op, conditions: [...op.conditions, created] }
          : op
      )
    )
  }, [])

  const updateCondition = useCallback(
    (
      operationId: string,
      conditionId: string,
      patch: Partial<ParamOverrideCondition>
    ) => {
      setOperations((prev) =>
        prev.map((op) =>
          op.id === operationId
            ? {
                ...op,
                conditions: op.conditions.map((c) =>
                  c.id === conditionId ? { ...c, ...patch } : c
                ),
              }
            : op
        )
      )
    },
    []
  )

  const removeCondition = useCallback(
    (operationId: string, conditionId: string) => {
      setOperations((prev) =>
        prev.map((op) =>
          op.id === operationId
            ? {
                ...op,
                conditions: op.conditions.filter((c) => c.id !== conditionId),
              }
            : op
        )
      )
    },
    []
  )

  // return_error draft
  const updateReturnErrorDraft = useCallback(
    (operationId: string, draftPatch: Partial<ReturnErrorDraft>) => {
      setOperations((prev) =>
        prev.map((op) => {
          if (op.id !== operationId) return op
          const draft = parseReturnErrorDraft(op.value_text)
          const nextDraft = { ...draft, ...draftPatch }
          return {
            ...op,
            value_text: buildReturnErrorValueText(nextDraft),
          }
        })
      )
    },
    []
  )

  // prune_objects draft
  const updatePruneObjectsDraft = useCallback(
    (
      operationId: string,
      updater:
        | Partial<PruneObjectsDraft>
        | ((draft: PruneObjectsDraft) => PruneObjectsDraft)
    ) => {
      setOperations((prev) =>
        prev.map((op) => {
          if (op.id !== operationId) return op
          const draft = op.prune_draft
          if (!draft) return op
          const nextDraft =
            typeof updater === 'function'
              ? updater(draft)
              : { ...draft, ...updater }
          return {
            ...op,
            // Keep unfinished rows and their IDs in local state. The serialized
            // value is only the valid payload, never the source of the next edit.
            prune_draft: nextDraft,
            value_text: buildPruneObjectsValueText(nextDraft),
          }
        })
      )
    },
    []
  )

  const addPruneRule = useCallback(
    (operationId: string) => {
      updatePruneObjectsDraft(operationId, (draft) => ({
        ...draft,
        simpleMode: false,
        rules: [...draft.rules, createDefaultCondition()],
      }))
    },
    [updatePruneObjectsDraft]
  )

  const updatePruneRule = useCallback(
    (operationId: string, ruleId: string, patch: Partial<PruneRule>) => {
      updatePruneObjectsDraft(operationId, (draft) => ({
        ...draft,
        rules: draft.rules.map((r) =>
          r.id === ruleId ? { ...r, ...patch } : r
        ),
      }))
    },
    [updatePruneObjectsDraft]
  )

  const removePruneRule = useCallback(
    (operationId: string, ruleId: string) => {
      updatePruneObjectsDraft(operationId, (draft) => ({
        ...draft,
        rules: draft.rules.filter((r) => r.id !== ruleId),
      }))
    },
    [updatePruneObjectsDraft]
  )

  // Drag and drop
  const resetDragState = useCallback(() => {
    setDraggedOperationId('')
    setDragOverOperationId('')
    setDragOverPosition('before')
  }, [])

  const handleDragStart = useCallback(
    (event: DragEvent, operationId: string) => {
      setDraggedOperationId(operationId)
      setSelectedOperationId(operationId)
      event.dataTransfer.effectAllowed = 'move'
      event.dataTransfer.setData('text/plain', operationId)
    },
    []
  )

  const handleDragOver = useCallback(
    (event: DragEvent, operationId: string) => {
      event.preventDefault()
      if (!draggedOperationId || draggedOperationId === operationId) return
      const rect = event.currentTarget.getBoundingClientRect()
      const position: 'before' | 'after' =
        event.clientY - rect.top > rect.height / 2 ? 'after' : 'before'
      setDragOverOperationId(operationId)
      setDragOverPosition(position)
      event.dataTransfer.dropEffect = 'move'
    },
    [draggedOperationId]
  )

  const handleDrop = useCallback(
    (event: DragEvent, operationId: string) => {
      event.preventDefault()
      const sourceId =
        draggedOperationId || event.dataTransfer.getData('text/plain')
      const position =
        dragOverOperationId === operationId ? dragOverPosition : 'before'
      if (sourceId && operationId && sourceId !== operationId) {
        setOperations((prev) =>
          reorderOperations(prev, sourceId, operationId, position)
        )
        setSelectedOperationId(sourceId)
      }
      resetDragState()
    },
    [draggedOperationId, dragOverOperationId, dragOverPosition, resetDragState]
  )

  // ---------------------------------------------------------------------------
  // Mode switching & templates
  // ---------------------------------------------------------------------------

  const buildVisualJson = useCallback((): string => {
    if (visualMode === 'legacy') {
      const trimmed = legacyValue.trim()
      if (!trimmed) return ''
      if (!verifyJSON(trimmed)) {
        throw new Error(t('Parameter override must be valid JSON format'))
      }
      const parsed = JSON.parse(trimmed) as unknown
      if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
        throw new Error(t('Legacy format must be a JSON object'))
      }
      return JSON.stringify(parsed, null, 2)
    }
    return buildOperationsJson(operations, { validate: true }, t)
  }, [legacyValue, operations, t, visualMode])

  const switchToJsonMode = useCallback(() => {
    if (editMode === 'json') return
    try {
      setJsonText(buildVisualJson())
      setJsonError('')
    } catch (error) {
      toast.error((error as Error).message)
      if (visualMode === 'legacy') {
        setJsonText(legacyValue)
      } else {
        setJsonText(buildOperationsJson(operations, { validate: false }, t))
      }
      setJsonError(
        (error as Error).message || t('Parameter configuration error')
      )
    }
    setEditMode('json')
  }, [buildVisualJson, editMode, legacyValue, operations, t, visualMode])

  const switchToVisualMode = useCallback(() => {
    if (editMode === 'visual') return
    const state = parseInitialState(jsonText, props.policyScope)
    if (state.editMode === 'json') {
      toast.error(t('Parameter override must be a valid JSON object'))
      return
    }
    setOperationSearch('')
    setModeFilter('all')
    setVisualMode(state.visualMode)
    setOperations(state.operations)
    setSelectedOperationId(state.operations[0]?.id || '')
    setLegacyValue(state.legacyValue)
    setJsonError('')
    setEditMode('visual')
    setTemplatePresetKey(
      state.visualMode === 'legacy' ? 'legacy_default' : 'operations_default'
    )
  }, [editMode, jsonText, t, props.policyScope])

  const fillTemplate = useCallback(
    (mode: 'fill' | 'append') => {
      setTemplateOpen(false)
      setModeFilter('all')
      setOperationSearch('')
      const preset =
        templates[templatePresetKey] || templates.operations_default
      const payload = preset.payload as Record<string, unknown>

      if (preset.kind === 'legacy') {
        if (mode === 'append' && visualMode === 'legacy') {
          const trimmed = legacyValue.trim()
          let parsedCurrent: Record<string, unknown> = {}
          if (trimmed) {
            if (!verifyJSON(trimmed)) {
              toast.error(t('Current legacy JSON is invalid, cannot append'))
              return
            }
            parsedCurrent = JSON.parse(trimmed) as Record<string, unknown>
          }
          const merged = { ...payload, ...parsedCurrent }
          const text = JSON.stringify(merged, null, 2)
          setVisualMode('legacy')
          setLegacyValue(text)
          setOperations([createDefaultOperation()])
          setJsonText(text)
          setJsonError('')
          setEditMode('visual')
        } else {
          const text = JSON.stringify(payload, null, 2)
          setVisualMode('legacy')
          setLegacyValue(text)
          setOperations([createDefaultOperation()])
          setJsonText(text)
          setJsonError('')
          setEditMode('visual')
        }
        return
      }

      const operationsPayload = ((payload as Record<string, unknown>)
        .operations || []) as Record<string, unknown>[]

      if (mode === 'append') {
        const appended = operationsPayload.map(normalizeOperation)
        const existing =
          visualMode === 'operations'
            ? operations.filter((o) => !isOperationBlank(o))
            : []
        const nextOps = [...existing, ...appended]
        setVisualMode('operations')
        setOperations(nextOps.length > 0 ? nextOps : appended)
        setSelectedOperationId(nextOps[0]?.id || appended[0]?.id || '')
        setLegacyValue('')
        setJsonError('')
        setEditMode('visual')
        setJsonText('')
      } else {
        const nextOps = operationsPayload.map(normalizeOperation)
        const finalOps =
          nextOps.length > 0 ? nextOps : [createDefaultOperation()]
        setVisualMode('operations')
        setOperations(finalOps)
        setSelectedOperationId(finalOps[0]?.id || '')
        setJsonText(JSON.stringify({ operations: operationsPayload }, null, 2))
        setJsonError('')
        setEditMode('visual')
      }
    },
    [legacyValue, operations, templatePresetKey, templates, visualMode, t]
  )

  const resetEditorState = useCallback(() => {
    setOperationSearch('')
    setModeFilter('all')
    const fallback = createDefaultOperation()
    setVisualMode('operations')
    setLegacyValue('')
    setOperations([fallback])
    setSelectedOperationId(fallback.id)
    setJsonText('')
    setJsonError('')
    setTemplatePresetKey('operations_default')
    setEditMode('visual')
  }, [])

  // JSON mode
  const handleJsonChange = useCallback(
    (nextValue: string) => {
      setJsonText(nextValue)
      const trimmed = nextValue.trim()
      if (!trimmed) {
        setJsonError('')
        return
      }
      setJsonError(verifyJSON(trimmed) ? '' : t('JSON format error'))
    },
    [t]
  )

  const visualValidationError = useMemo(() => {
    if (editMode !== 'visual') return ''
    try {
      buildVisualJson()
      return ''
    } catch (error) {
      return (error as Error)?.message || t('Parameter configuration error')
    }
  }, [buildVisualJson, editMode, t])

  // Save
  const handleSave = useCallback(
    (next?: ParameterField) => {
      try {
        let result = ''
        if (editMode === 'json') {
          const trimmed = jsonText.trim()
          if (trimmed) {
            if (!verifyJSON(trimmed)) {
              throw new Error(t('Parameter override must be valid JSON format'))
            }
            result = JSON.stringify(JSON.parse(trimmed), null, 2)
          }
        } else {
          result = buildVisualJson()
        }
        if (props.policyScope) {
          const error = validatePolicyOverride(
            JSON.parse(result || '{}'),
            props.policyScope,
            t
          )
          if (error) throw new Error(error)
        }
        if (
          props.navigation &&
          editMode === 'visual' &&
          visualMode === 'operations' &&
          operations === initialOperations.current
        ) {
          result = props.value
        }
        if (next && props.navigation) {
          props.navigation.onSwitch(next, result)
          return
        }
        props.onSave(result)
        if (!props.navigation) props.onOpenChange(false)
      } catch (error) {
        toast.error((error as Error).message)
      }
    },
    [buildVisualJson, editMode, jsonText, props, t, operations, visualMode]
  )

  // Expand/collapse all conditions
  const expandAllConditions = useCallback(() => {
    if (!selectedOperation) return
    const map: Record<string, boolean> = {}
    for (const c of selectedOperation.conditions) map[c.id] = true
    setExpandedConditions((prev) => ({ ...prev, ...map }))
  }, [selectedOperation])

  const collapseAllConditions = useCallback(() => {
    if (!selectedOperation) return
    const map: Record<string, boolean> = {}
    for (const c of selectedOperation.conditions) map[c.id] = false
    setExpandedConditions((prev) => ({ ...prev, ...map }))
  }, [selectedOperation])

  // ---------------------------------------------------------------------------
  // Render
  // ---------------------------------------------------------------------------

  return (
    <ParameterEditor
      open={props.open}
      onOpenChange={props.onOpenChange}
      navigation={props.navigation}
      heading={
        props.responseBody
          ? t('Response Body Override')
          : t('Request Body Override')
      }
      onSubmit={handleSave}
      mode={editMode}
      onModeChange={(mode) => {
        if (mode === 'json') switchToJsonMode()
        else switchToVisualMode()
      }}
      tools={
        !props.policyScope && (
          <Popover open={templateOpen} onOpenChange={setTemplateOpen}>
            <PopoverTrigger
              render={
                <Button
                  type='button'
                  size='sm'
                  className='ml-auto'
                  variant='outline'
                />
              }
            >
              <Layers />
              {t('Template')}
              <ChevronDown />
            </PopoverTrigger>
            <PopoverContent align='end' className='max-w-[calc(100vw-2rem)]'>
              <Combobox
                options={templatePresetOptions.map((o) => ({
                  value: o.value,
                  label: t(o.label),
                }))}
                value={templatePresetKey}
                onValueChange={(v) =>
                  setTemplatePresetKey(v || 'operations_default')
                }
                aria-label={t('Template')}
                className='h-8 w-full'
              />
              <div className='flex flex-wrap items-center justify-end gap-2'>
                <Button
                  type='button'
                  variant='outline'
                  size='sm'
                  onClick={() => fillTemplate('fill')}
                >
                  {t('Fill Template')}
                </Button>
                <Button
                  type='button'
                  variant='ghost'
                  size='sm'
                  onClick={() => fillTemplate('append')}
                >
                  {t('Append Template')}
                </Button>
              </div>
            </PopoverContent>
          </Popover>
        )
      }
      title={
        props.responseBody
          ? t('Response Body Override')
          : t('Parameter Override')
      }
      description={
        props.responseBody
          ? t(
              'Apply rules to successful JSON responses and each JSON event in an SSE stream. Billing is unchanged.'
            )
          : t(
              'Create request parameter override rules with a visual editor or raw JSON.'
            )
      }
      status={
        visualValidationError || jsonError ? (
          <span
            className='text-destructive'
            title={visualValidationError || jsonError}
          >
            {visualValidationError || jsonError}
          </span>
        ) : undefined
      }
      actions={
        <Button
          type='button'
          variant='ghost'
          size='sm'
          onClick={resetEditorState}
        >
          {t('Reset')}
        </Button>
      }
    >
      <TabsContent value='visual' className='min-h-0 overflow-hidden'>
        {visualMode === 'legacy' ? (
          <div className='h-full overflow-auto p-4'>
            <p className='text-muted-foreground mb-2 text-sm'>
              {t('Legacy Format (JSON Object)')}
            </p>
            <JsonCodeEditor
              value={legacyValue}
              onChange={setLegacyValue}
              placeholder={JSON.stringify(
                templates.legacy_default.payload,
                null,
                2
              )}
              heightClassName='h-[max(12rem,50dvh)]'
              ariaLabel={t('Legacy Format (JSON Object)')}
            />
            <p className='text-muted-foreground mt-2 text-xs'>
              {t(
                'Edit JSON object directly. Suitable for simple parameter overrides.'
              )}
            </p>
          </div>
        ) : (
          <div className='grid h-full min-h-0 grid-rows-[40%_1fr] lg:grid-cols-[56%_44%] lg:grid-rows-1'>
            <div className='flex min-h-0 min-w-0 flex-col border-r border-b lg:border-b-0'>
              <div className='flex shrink-0 items-center gap-2 border-b px-3 py-2.5'>
                <div className='relative min-w-0 flex-1'>
                  <Search className='text-muted-foreground absolute top-2 left-2 size-4' />
                  <Input
                    value={operationSearch}
                    onChange={(e) => setOperationSearch(e.target.value)}
                    placeholder={t('Search rules...')}
                    aria-label={t('Search rules...')}
                    className='h-8 rounded-md pl-8 text-xs'
                  />
                </div>
                <Combobox
                  className='h-8 w-[30%] text-xs'
                  aria-label={t('Operation')}
                  value={modeFilter}
                  onValueChange={(v) => setModeFilter(v || 'all')}
                  options={[
                    { value: 'all', label: t('All operations') },
                    ...Array.from(
                      new Set(operations.map((op) => op.mode)),
                      (mode) => ({
                        value: mode,
                        label: t(operationLabel(mode, props.policyScope)),
                      })
                    ),
                  ]}
                />
                <Button type='button' onClick={addOperation}>
                  <Plus />
                  {t('Add rule')}
                </Button>
              </div>
              <ParameterTable
                label={t('Rules')}
                columns={[
                  [t('Order'), 'w-[10%]'],
                  [t('Operation Type'), 'w-[23%]'],
                  [t('Target Field Path'), 'w-[32%]'],
                  [t('Value / Source'), 'w-[25%]'],
                  [t('Conditions'), 'w-[10%]'],
                ]}
              >
                {filteredOperations.map(({ operation, index }) => {
                  const meta = MODE_META[operation.mode] || MODE_META.set
                  const path =
                    meta.path || meta.pathOptional
                      ? operation.path
                      : operation.to
                  const label = t(
                    operationLabel(operation.mode, props.policyScope)
                  )
                  const value = meta.value
                    ? JSON.stringify(parseLooseValue(operation.value_text))
                    : (operation.policyOptions.target ?? operation.from)
                  const isDropTarget =
                    dragOverOperationId === operation.id &&
                    draggedOperationId !== operation.id
                  return (
                    <TableRow
                      key={operation.id}
                      tabIndex={0}
                      aria-selected={operation.id === selectedOperation?.id}
                      draggable={operations.length > 1}
                      title={
                        operation.description ||
                        getOperationSummary(operation, index, label)
                      }
                      onClick={() => setSelectedOperationId(operation.id)}
                      onDragStart={(e) => handleDragStart(e, operation.id)}
                      onDragOver={(e) => handleDragOver(e, operation.id)}
                      onDrop={(e) => handleDrop(e, operation.id)}
                      onDragEnd={resetDragState}
                      onKeyDown={(e: KeyboardEvent) => {
                        if (e.key === 'Enter' || e.key === ' ') {
                          e.preventDefault()
                          setSelectedOperationId(operation.id)
                        }
                        if (
                          e.altKey &&
                          (e.key === 'ArrowUp' || e.key === 'ArrowDown')
                        ) {
                          e.preventDefault()
                          const up = e.key === 'ArrowUp'
                          const other = operations[index + (up ? -1 : 1)]
                          if (other) {
                            setOperations(
                              reorderOperations(
                                operations,
                                operation.id,
                                other.id,
                                up ? 'before' : 'after'
                              )
                            )
                          }
                        }
                      }}
                      className={cn(
                        'focus-visible:-outline-offset-2',
                        operation.id === draggedOperationId && 'opacity-50',
                        isDropTarget &&
                          dragOverPosition === 'before' &&
                          '[&>td]:border-t-2 [&>td]:border-t-primary',
                        isDropTarget &&
                          dragOverPosition === 'after' &&
                          '[&>td]:border-b-2 [&>td]:border-b-primary'
                      )}
                    >
                      <TableCell className='text-muted-foreground'>
                        <span className='flex items-center gap-1'>
                          <GripVertical className='size-4 cursor-grab' />
                          {formatNumber(index + 1)}
                        </span>
                      </TableCell>
                      <TableCell title={label}>
                        <OperationBadge mode={operation.mode} label={label} />
                      </TableCell>
                      <TableCell className='font-mono' title={path}>
                        {path || '—'}
                      </TableCell>
                      <TableCell
                        className={cn(
                          'font-mono',
                          meta.value
                            ? 'text-amber-700 dark:text-amber-300'
                            : 'text-muted-foreground'
                        )}
                        title={value}
                      >
                        {value || '—'}
                      </TableCell>
                      <TableCell className='text-muted-foreground'>
                        {operation.conditions.length ? (
                          <span className='flex items-center gap-1'>
                            <GitBranch className='size-3.5' />
                            {formatNumber(operation.conditions.length)}
                          </span>
                        ) : (
                          '—'
                        )}
                      </TableCell>
                    </TableRow>
                  )
                })}
                {!filteredOperations.length && (
                  <TableRow>
                    <TableCell
                      colSpan={5}
                      className='text-muted-foreground text-center'
                    >
                      {t('No matching rules')}
                    </TableCell>
                  </TableRow>
                )}
              </ParameterTable>
              <div className='text-muted-foreground hidden shrink-0 items-center gap-2 border-t px-3 py-2 text-xs sm:flex'>
                <GripVertical className='size-4' />
                {t('Drag to reorder')} · Alt + ↑ / ↓{' '}
                <span className='ml-auto'>
                  {t('Rules')} {formatNumber(operationCount)}/
                  {formatNumber(operations.length)}
                </span>
              </div>
            </div>

            {/* Right panel - Rule editor */}
            <div className='bg-muted/15 flex min-h-0 min-w-0 flex-col overflow-y-auto'>
              {selectedOperation ? (
                <RuleEditor
                  key={selectedOperation.id}
                  responseBody={props.responseBody}
                  policyScope={props.policyScope}
                  operation={selectedOperation}
                  operationIndex={selectedOperationIndex}
                  operations={operations}
                  returnErrorDraft={returnErrorDraft}
                  pruneObjectsDraft={pruneObjectsDraft}
                  expandedConditions={expandedConditions}
                  setExpandedConditions={setExpandedConditions}
                  updateOperation={updateOperation}
                  duplicateOperation={duplicateOperation}
                  removeOperation={removeOperation}
                  addCondition={addCondition}
                  updateCondition={updateCondition}
                  removeCondition={removeCondition}
                  updateReturnErrorDraft={updateReturnErrorDraft}
                  updatePruneObjectsDraft={updatePruneObjectsDraft}
                  addPruneRule={addPruneRule}
                  updatePruneRule={updatePruneRule}
                  removePruneRule={removePruneRule}
                  expandAllConditions={expandAllConditions}
                  collapseAllConditions={collapseAllConditions}
                />
              ) : (
                <div className='flex flex-1 items-center justify-center'>
                  <p className='text-muted-foreground text-sm'>
                    {t('Select a rule to edit.')}
                  </p>
                </div>
              )}

              {visualValidationError && (
                <div className='border-t px-4 py-2'>
                  <p className='text-destructive text-xs'>
                    {visualValidationError}
                  </p>
                </div>
              )}
            </div>
          </div>
        )}
      </TabsContent>
      <TabsContent value='json' className='flex min-h-0 flex-col p-3'>
        <div className='mb-2 flex items-center gap-2'>
          <span className='text-muted-foreground text-xs'>
            {t('Advanced text editing')}
          </span>
        </div>
        <JsonCodeEditor
          value={jsonText}
          onChange={handleJsonChange}
          placeholder={JSON.stringify(
            templates.operations_default.payload,
            null,
            2
          )}
          className='flex min-h-0 flex-1 flex-col'
          heightClassName='min-h-0 flex-1'
          aria-invalid={Boolean(jsonError)}
          ariaLabel={t('Advanced text editing')}
        />
        <p className='text-muted-foreground mt-2 text-xs'>
          {t('Edit JSON text directly. Format will be validated on save.')}
        </p>
        {jsonError && (
          <p className='text-destructive mt-1 text-xs'>{jsonError}</p>
        )}
      </TabsContent>
    </ParameterEditor>
  )
}

// ---------------------------------------------------------------------------
// RuleEditor sub-component
// ---------------------------------------------------------------------------

type RuleEditorProps = {
  responseBody?: boolean
  policyScope?: ParameterPolicyScope
  operation: ParamOverrideOperation
  operationIndex: number
  operations: ParamOverrideOperation[]
  returnErrorDraft: ReturnErrorDraft | null
  pruneObjectsDraft: PruneObjectsDraft | null
  expandedConditions: Record<string, boolean>
  setExpandedConditions: React.Dispatch<
    React.SetStateAction<Record<string, boolean>>
  >
  updateOperation: (
    operationId: string,
    patch: Partial<ParamOverrideOperation>
  ) => void
  duplicateOperation: (operationId: string) => void
  removeOperation: (operationId: string) => void
  addCondition: (operationId: string) => void
  updateCondition: (
    operationId: string,
    conditionId: string,
    patch: Partial<ParamOverrideCondition>
  ) => void
  removeCondition: (operationId: string, conditionId: string) => void
  updateReturnErrorDraft: (
    operationId: string,
    draftPatch: Partial<ReturnErrorDraft>
  ) => void
  updatePruneObjectsDraft: (
    operationId: string,
    updater:
      | Partial<PruneObjectsDraft>
      | ((draft: PruneObjectsDraft) => PruneObjectsDraft)
  ) => void
  addPruneRule: (operationId: string) => void
  updatePruneRule: (
    operationId: string,
    ruleId: string,
    patch: Partial<PruneRule>
  ) => void
  removePruneRule: (operationId: string, ruleId: string) => void
  expandAllConditions: () => void
  collapseAllConditions: () => void
}

function RuleEditor(ruleEditorProps: RuleEditorProps) {
  const { t } = useTranslation()
  const operation = ruleEditorProps.operation
  if (operation.migratedDelivery) {
    return <VideoDeliveryPreview operation={operation.migratedDelivery} />
  }
  const mode = operation.mode || 'set'
  const returnErrorDraft =
    mode === 'return_error' ? ruleEditorProps.returnErrorDraft : null
  const pruneObjectsDraft =
    mode === 'prune_objects' ? ruleEditorProps.pruneObjectsDraft : null
  const meta = MODE_META[mode] || MODE_META.set
  const conditions = operation.conditions
  const syncFromTarget =
    mode === 'sync_fields' ? parseSyncTargetSpec(operation.from) : null
  const syncToTarget =
    mode === 'sync_fields' ? parseSyncTargetSpec(operation.to) : null

  return (
    <div className='min-w-0 space-y-3 p-4 pt-0 [&_input]:rounded-md [&_textarea]:rounded-md'>
      {/* Header */}
      <div className='flex min-h-[53px] items-center justify-between border-b'>
        <div className='flex min-w-0 items-center gap-2'>
          <span className='shrink-0 text-sm font-medium'>{t('Edit rule')}</span>
          <Badge variant='secondary'>
            #{ruleEditorProps.operationIndex + 1}
          </Badge>
        </div>
        <div className='flex shrink-0 items-center gap-1'>
          <Button
            type='button'
            variant='ghost'
            size='icon-sm'
            aria-label={t('Duplicate')}
            title={t('Duplicate')}
            onClick={() => ruleEditorProps.duplicateOperation(operation.id)}
          >
            <Copy />
          </Button>
          <Button
            type='button'
            variant='ghost'
            size='icon-sm'
            aria-label={t('Delete')}
            title={t('Delete')}
            className='hover:text-destructive'
            onClick={() => ruleEditorProps.removeOperation(operation.id)}
          >
            <Trash2 />
          </Button>
        </div>
      </div>

      {/* Operation type + path */}
      <div className='grid grid-cols-[minmax(0,2fr)_minmax(0,3fr)] gap-3'>
        <div className='space-y-1.5'>
          <label className='text-xs font-medium'>{t('Operation Type')}</label>
          <Combobox
            aria-label={t('Operation Type')}
            options={OPERATION_MODE_OPTIONS.filter((o) =>
              ruleEditorProps.responseBody
                ? RESPONSE_BODY_MODES.has(o.value)
                : policyModeAvailable(o.value, ruleEditorProps.policyScope)
            ).map((o) => ({
              value: o.value,
              label: t(operationLabel(o.value, ruleEditorProps.policyScope)),
            }))}
            value={mode}
            onValueChange={(nextMode) =>
              nextMode !== null &&
              ruleEditorProps.updateOperation(operation.id, {
                mode: nextMode,
                ...(nextMode === 'convert_media' &&
                  ruleEditorProps.policyScope !== 'channel' && {
                    policyOptions: { kind: 'audio', target: 'base64' },
                  }),
              })
            }
            className='h-8'
          />
        </div>
        {(meta.path || meta.pathOptional) && (
          <div className='space-y-1.5'>
            <label className='text-xs font-medium'>
              {t(getModePathLabel(mode))}
            </label>
            <Input
              aria-label={t(getModePathLabel(mode))}
              value={operation.path}
              onChange={(e) =>
                ruleEditorProps.updateOperation(operation.id, {
                  path: e.target.value,
                })
              }
              placeholder={
                ruleEditorProps.responseBody
                  ? 'model'
                  : getModePathPlaceholder(mode, ruleEditorProps.policyScope)
              }
              className='h-8'
            />
          </div>
        )}
      </div>

      {/* Mode description */}
      {ruleEditorProps.policyScope && policyModes.has(mode) && (
        <PolicyActionFields
          mode={mode}
          channel={ruleEditorProps.policyScope === 'channel'}
          value={operation.policyOptions}
          onChange={(policyOptions) =>
            ruleEditorProps.updateOperation(operation.id, { policyOptions })
          }
        />
      )}
      {mode !== 'set' && mode !== 'delete' && MODE_DESCRIPTIONS[mode] && (
        <p className='text-muted-foreground text-xs'>
          {t(MODE_DESCRIPTIONS[mode])}
        </p>
      )}

      {/* Value section */}
      {meta.value && (
        <>
          {returnErrorDraft && (
            <ReturnErrorEditor
              operationId={operation.id}
              draft={returnErrorDraft}
              updateDraft={ruleEditorProps.updateReturnErrorDraft}
            />
          )}
          {pruneObjectsDraft && (
            <PruneObjectsEditor
              operationId={operation.id}
              draft={pruneObjectsDraft}
              updateDraft={ruleEditorProps.updatePruneObjectsDraft}
              addRule={ruleEditorProps.addPruneRule}
              updateRule={ruleEditorProps.updatePruneRule}
              removeRule={ruleEditorProps.removePruneRule}
            />
          )}
          {!returnErrorDraft && !pruneObjectsDraft && (
            <div className='space-y-1.5'>
              <div className='flex items-center justify-between'>
                <label className='text-xs font-medium'>
                  {t(getModeValueLabel(mode))}
                </label>
                {operation.value_text.trim().startsWith('{') && (
                  <Button
                    type='button'
                    variant='ghost'
                    size='sm'
                    className='text-muted-foreground h-auto px-1.5 py-0.5 text-xs'
                    onClick={() => {
                      try {
                        const parsed = JSON.parse(operation.value_text)
                        ruleEditorProps.updateOperation(operation.id, {
                          value_text: JSON.stringify(parsed, null, 2),
                        })
                      } catch {
                        /* not valid JSON */
                      }
                    }}
                  >
                    {t('Format')}
                  </Button>
                )}
              </div>
              <Textarea
                value={operation.value_text}
                onChange={(e) =>
                  ruleEditorProps.updateOperation(operation.id, {
                    value_text: e.target.value,
                  })
                }
                placeholder={getModeValuePlaceholder(
                  mode,
                  ruleEditorProps.policyScope
                )}
                aria-label={t(getModeValueLabel(mode))}
                rows={1}
                className='max-h-[200px] min-h-9 resize-y overflow-y-auto font-mono text-xs'
              />
            </div>
          )}
        </>
      )}

      {/* keep_origin */}
      {meta.keepOrigin && (
        <div className='flex items-center justify-between gap-2'>
          <p className='text-muted-foreground text-xs'>
            {t('Keep original value (skip if target exists)')}
          </p>
          <Switch
            aria-label={t('Keep original value (skip if target exists)')}
            checked={operation.keep_origin}
            onCheckedChange={(checked) =>
              ruleEditorProps.updateOperation(operation.id, {
                keep_origin: checked,
              })
            }
          />
        </div>
      )}

      {/* sync_fields */}
      {mode === 'sync_fields' && syncFromTarget && syncToTarget && (
        <SyncFieldsEditor
          bodyOnly={!!ruleEditorProps.policyScope}
          operationId={operation.id}
          syncFromTarget={syncFromTarget}
          syncToTarget={syncToTarget}
          updateOperation={ruleEditorProps.updateOperation}
        />
      )}
      {(meta.from || meta.to !== undefined) && mode !== 'sync_fields' && (
        <div className='grid gap-3 sm:grid-cols-2'>
          {(meta.from || meta.to === false) && (
            <div className='space-y-1.5'>
              <label className='text-xs font-medium'>
                {mode === 'copy_from_header' && ruleEditorProps.responseBody
                  ? t('Source Response Header')
                  : t(getModeFromLabel(mode))}
              </label>
              <Input
                value={operation.from}
                onChange={(e) =>
                  ruleEditorProps.updateOperation(operation.id, {
                    from: e.target.value,
                  })
                }
                placeholder={
                  ruleEditorProps.policyScope && mode.includes('header')
                    ? 'X-Request-Id'
                    : getModeFromPlaceholder(mode)
                }
                className='h-8'
              />
            </div>
          )}
          {(meta.to || meta.to === false) && (
            <div className='space-y-1.5'>
              <label className='text-xs font-medium'>
                {t(getModeToLabel(mode))}
              </label>
              <Input
                value={operation.to}
                onChange={(e) =>
                  ruleEditorProps.updateOperation(operation.id, {
                    to: e.target.value,
                  })
                }
                placeholder={
                  ruleEditorProps.policyScope && mode.includes('header')
                    ? 'X-Feature'
                    : getModeToPlaceholder(mode)
                }
                className='h-8'
              />
            </div>
          )}
        </div>
      )}

      {/* Description */}
      <div className='space-y-1.5'>
        <div className='flex items-center justify-between'>
          <label className='text-xs font-medium'>
            {t('Rule Description (optional)')}
          </label>
          <span className='text-muted-foreground text-[10px]'>
            {operation.description.length}/180
          </span>
        </div>
        <Input
          aria-label={t('Rule Description (optional)')}
          value={operation.description}
          onChange={(e) =>
            ruleEditorProps.updateOperation(operation.id, {
              description: e.target.value,
            })
          }
          placeholder={t(
            'e.g. Clean tool parameters to avoid upstream validation errors'
          )}
          maxLength={180}
          className='h-8'
        />
      </div>

      {/* Conditions */}
      {ruleEditorProps.policyScope && (
        <p className='text-muted-foreground text-xs break-words'>
          {t('Condition variables')} ·{' '}
          <code>
            model, original_model, user_id, user_group, token_group,
            using_group, request_path, request_headers
          </code>
          {ruleEditorProps.policyScope === 'channel' && (
            <code>
              , upstream_model, channel_id, channel_type, retry.index, is_retry,
              last_error.code
            </code>
          )}
        </p>
      )}
      <div className='border-t pt-3'>
        <div className='mb-2 flex flex-wrap items-center justify-between gap-1'>
          <div className='flex items-center gap-2'>
            <span className='text-sm font-medium'>{t('Conditions')}</span>
            <Select
              items={[
                { value: 'OR', label: t('Match Any (OR)') },
                { value: 'AND', label: t('Match All (AND)') },
              ]}
              value={operation.logic || 'OR'}
              onValueChange={(v) =>
                v !== null &&
                ruleEditorProps.updateOperation(operation.id, {
                  logic: v,
                })
              }
            >
              <SelectTrigger className='h-8 w-[120px] text-xs'>
                <SelectValue />
              </SelectTrigger>
              <SelectContent alignItemWithTrigger={false}>
                <SelectGroup>
                  <SelectItem value='OR'>{t('Match Any (OR)')}</SelectItem>
                  <SelectItem value='AND'>{t('Match All (AND)')}</SelectItem>
                </SelectGroup>
              </SelectContent>
            </Select>
          </div>
          <div className='flex items-center gap-1'>
            {conditions.length > 0 && (
              <>
                <Button
                  type='button'
                  variant='ghost'
                  size='icon-sm'
                  aria-label={t('Expand All')}
                  title={t('Expand All')}
                  className='h-7 text-xs'
                  onClick={ruleEditorProps.expandAllConditions}
                >
                  <ChevronDown className='mr-1 h-3 w-3' />
                </Button>
                <Button
                  type='button'
                  variant='ghost'
                  size='icon-sm'
                  aria-label={t('Collapse All')}
                  title={t('Collapse All')}
                  className='h-7 text-xs'
                  onClick={ruleEditorProps.collapseAllConditions}
                >
                  <ChevronUp className='mr-1 h-3 w-3' />
                </Button>
              </>
            )}
            <Button
              type='button'
              variant='outline'
              size='sm'
              className='h-7 text-xs'
              onClick={() => ruleEditorProps.addCondition(operation.id)}
            >
              <Plus className='mr-1 h-3 w-3' />
              {t('Add Condition')}
            </Button>
          </div>
        </div>

        {conditions.length === 0 ? (
          <p className='text-muted-foreground text-xs'>
            {t('When no conditions are set, the operation always executes.')}
          </p>
        ) : (
          <div className='space-y-2'>
            {conditions.map((condition) => (
              <ConditionEditor
                key={condition.id}
                condition={condition}
                operationId={operation.id}
                expanded={
                  ruleEditorProps.expandedConditions[condition.id] ?? false
                }
                onExpandedChange={(expanded) =>
                  ruleEditorProps.setExpandedConditions((prev) => ({
                    ...prev,
                    [condition.id]: expanded,
                  }))
                }
                updateCondition={ruleEditorProps.updateCondition}
                removeCondition={ruleEditorProps.removeCondition}
              />
            ))}
          </div>
        )}
      </div>
      <ParameterPreview
        value={JSON.stringify(buildOperationPayload(operation), null, 2)}
      />
    </div>
  )
}

// ---------------------------------------------------------------------------
// ConditionEditor
// ---------------------------------------------------------------------------

type ConditionEditorProps = {
  condition: ParamOverrideCondition
  operationId: string
  expanded: boolean
  onExpandedChange: (expanded: boolean) => void
  updateCondition: (
    operationId: string,
    conditionId: string,
    patch: Partial<ParamOverrideCondition>
  ) => void
  removeCondition: (operationId: string, conditionId: string) => void
}

function ConditionEditor(conditionEditorProps: ConditionEditorProps) {
  const { t } = useTranslation()
  const condition = conditionEditorProps.condition
  const patch = (changes: Partial<ParamOverrideCondition>) =>
    conditionEditorProps.updateCondition(
      conditionEditorProps.operationId,
      condition.id,
      changes
    )

  return (
    <Collapsible
      open={conditionEditorProps.expanded}
      onOpenChange={conditionEditorProps.onExpandedChange}
    >
      <div className='grid min-w-0 grid-cols-[1fr_1fr_1fr_auto_auto] items-center gap-1.5'>
        <Input
          aria-label={t('Field Path')}
          value={condition.path}
          onChange={(event) => patch({ path: event.target.value })}
          placeholder='model'
          className='h-8 min-w-0 px-2 font-mono text-xs'
        />
        <Combobox
          aria-label={t('Match Mode')}
          options={CONDITION_MODE_OPTIONS.map((item) => ({
            value: item.value,
            label: t(item.label),
          }))}
          value={condition.mode}
          onValueChange={(mode) => {
            if (mode) patch({ mode })
          }}
          className='h-8 text-xs'
        />
        <Input
          aria-label={t('Match Value')}
          value={condition.value_text}
          disabled={!!condition.value_path.trim()}
          onChange={(event) => patch({ value_text: event.target.value })}
          placeholder={
            condition.value_path ||
            (condition.mode === 'regex' ? '^gpt-' : 'gpt')
          }
          className='h-8 min-w-0 px-2 font-mono text-xs'
        />
        <CollapsibleTrigger
          aria-label={t('Condition Settings')}
          title={t('Condition Settings')}
          className={cn(
            'hover:bg-muted flex size-6 items-center justify-center rounded',
            (condition.invert ||
              condition.pass_missing_key ||
              condition.value_path) &&
              'bg-primary/15 text-primary'
          )}
        >
          {conditionEditorProps.expanded ? (
            <ChevronUp className='size-4' />
          ) : (
            <ChevronDown className='size-4' />
          )}
        </CollapsibleTrigger>
        <Button
          type='button'
          variant='ghost'
          size='icon-xs'
          aria-label={t('Delete Condition')}
          title={t('Delete Condition')}
          onClick={() =>
            conditionEditorProps.removeCondition(
              conditionEditorProps.operationId,
              condition.id
            )
          }
        >
          <Trash2 />
        </Button>
      </div>
      <CollapsibleContent>
        <div className='bg-muted/30 mt-1 space-y-2 rounded-md border p-2'>
          <div className='space-y-1'>
            <label
              htmlFor={`${condition.id}-value-path`}
              className='text-[10px] font-medium'
            >
              {t('Match Value Path (optional)')}
            </label>
            <Input
              id={`${condition.id}-value-path`}
              value={condition.value_path}
              onChange={(e) => patch({ value_path: e.target.value })}
              placeholder='tool_choice.allowed_tools.tools.#.function.name'
              className='h-8 text-xs'
            />
          </div>
          <div className='flex flex-wrap gap-4'>
            <label className='flex items-center gap-2 text-xs'>
              <Switch
                checked={condition.invert}
                onCheckedChange={(checked) => patch({ invert: checked })}
              />
              {t('Invert match')}
            </label>
            <label className='flex items-center gap-2 text-xs'>
              <Switch
                checked={condition.pass_missing_key}
                onCheckedChange={(checked) =>
                  patch({ pass_missing_key: checked })
                }
              />
              {t('Pass when key is missing')}
            </label>
          </div>
        </div>
      </CollapsibleContent>
    </Collapsible>
  )
}

// ---------------------------------------------------------------------------
// ReturnErrorEditor
// ---------------------------------------------------------------------------

type ReturnErrorEditorProps = {
  operationId: string
  draft: ReturnErrorDraft
  updateDraft: (
    operationId: string,
    draftPatch: Partial<ReturnErrorDraft>
  ) => void
}

function ReturnErrorEditor(returnErrorEditorProps: ReturnErrorEditorProps) {
  const { t } = useTranslation()
  const draft = returnErrorEditorProps.draft

  return (
    <div className='rounded-lg border p-3'>
      <div className='mb-2 flex items-center justify-between'>
        <span className='text-sm font-medium'>
          {t('Custom Error Response')}
        </span>
        <div className='flex items-center gap-1'>
          <span className='text-muted-foreground text-xs'>{t('Mode')}</span>
          <Button
            type='button'
            variant={draft.simpleMode ? 'default' : 'outline'}
            size='sm'
            className='h-7 text-xs'
            onClick={() =>
              returnErrorEditorProps.updateDraft(
                returnErrorEditorProps.operationId,
                { simpleMode: true }
              )
            }
          >
            {t('Simple')}
          </Button>
          <Button
            type='button'
            variant={draft.simpleMode ? 'outline' : 'default'}
            size='sm'
            className='h-7 text-xs'
            onClick={() =>
              returnErrorEditorProps.updateDraft(
                returnErrorEditorProps.operationId,
                { simpleMode: false }
              )
            }
          >
            {t('Advanced')}
          </Button>
        </div>
      </div>

      <div className='space-y-1.5'>
        <Label required className='text-xs font-medium'>
          {t('Error Message')}
        </Label>
        <Textarea
          value={draft.message}
          onChange={(e) =>
            returnErrorEditorProps.updateDraft(
              returnErrorEditorProps.operationId,
              { message: e.target.value }
            )
          }
          placeholder={t('e.g. This request does not meet access policy')}
          rows={2}
          className='text-xs'
        />
      </div>

      {draft.simpleMode ? (
        <p className='text-muted-foreground mt-2 text-xs'>
          {t(
            'Simple mode only returns message; status code and error type use system defaults.'
          )}
        </p>
      ) : (
        <>
          <div className='mt-3 grid gap-3 sm:grid-cols-3'>
            <div className='space-y-1'>
              <label className='text-xs font-medium'>{t('Status Code')}</label>
              <Input
                value={String(draft.statusCode ?? '')}
                onChange={(e) =>
                  returnErrorEditorProps.updateDraft(
                    returnErrorEditorProps.operationId,
                    { statusCode: Number.parseInt(e.target.value, 10) || 400 }
                  )
                }
                placeholder='400'
                className='h-8 text-xs'
              />
            </div>
            <div className='space-y-1'>
              <label className='text-xs font-medium'>
                {t('Error Code (optional)')}
              </label>
              <Input
                value={draft.code}
                onChange={(e) =>
                  returnErrorEditorProps.updateDraft(
                    returnErrorEditorProps.operationId,
                    { code: e.target.value }
                  )
                }
                placeholder='forced_bad_request'
                className='h-8 text-xs'
              />
            </div>
            <div className='space-y-1'>
              <label className='text-xs font-medium'>
                {t('Error Type (optional)')}
              </label>
              <Input
                value={draft.type}
                onChange={(e) =>
                  returnErrorEditorProps.updateDraft(
                    returnErrorEditorProps.operationId,
                    { type: e.target.value }
                  )
                }
                placeholder='invalid_request_error'
                className='h-8 text-xs'
              />
            </div>
          </div>
          <div className='mt-2 flex items-center gap-2'>
            <span className='text-muted-foreground text-xs'>
              {t('Retry Suggestion')}
            </span>
            <Button
              type='button'
              variant={draft.skipRetry ? 'default' : 'outline'}
              size='sm'
              className='h-7 text-xs'
              onClick={() =>
                returnErrorEditorProps.updateDraft(
                  returnErrorEditorProps.operationId,
                  { skipRetry: true }
                )
              }
            >
              {t('Stop Retry')}
            </Button>
            <Button
              type='button'
              variant={draft.skipRetry ? 'outline' : 'default'}
              size='sm'
              className='h-7 text-xs'
              onClick={() =>
                returnErrorEditorProps.updateDraft(
                  returnErrorEditorProps.operationId,
                  { skipRetry: false }
                )
              }
            >
              {t('Allow Retry')}
            </Button>
          </div>
          <div className='mt-2 flex flex-wrap gap-1'>
            {[
              {
                label: 'Bad Request',
                statusCode: 400,
                code: 'invalid_request',
                type: 'invalid_request_error',
              },
              {
                label: 'Unauthorized',
                statusCode: 401,
                code: 'unauthorized',
                type: 'authentication_error',
              },
              {
                label: 'Rate Limited',
                statusCode: 429,
                code: 'rate_limited',
                type: 'rate_limit_error',
              },
            ].map((preset) => (
              <Button
                key={preset.code}
                type='button'
                variant='outline'
                size='sm'
                className='h-6 text-[10px]'
                onClick={() =>
                  returnErrorEditorProps.updateDraft(
                    returnErrorEditorProps.operationId,
                    {
                      statusCode: preset.statusCode,
                      code: preset.code,
                      type: preset.type,
                    }
                  )
                }
              >
                {t(preset.label)}
              </Button>
            ))}
          </div>
        </>
      )}
    </div>
  )
}

// ---------------------------------------------------------------------------
// PruneObjectsEditor
// ---------------------------------------------------------------------------

type PruneObjectsEditorProps = {
  operationId: string
  draft: PruneObjectsDraft
  updateDraft: (
    operationId: string,
    updater:
      | Partial<PruneObjectsDraft>
      | ((draft: PruneObjectsDraft) => PruneObjectsDraft)
  ) => void
  addRule: (operationId: string) => void
  updateRule: (
    operationId: string,
    ruleId: string,
    patch: Partial<PruneRule>
  ) => void
  removeRule: (operationId: string, ruleId: string) => void
}

function PruneObjectsEditor(pruneObjectsEditorProps: PruneObjectsEditorProps) {
  const { t } = useTranslation()
  const draft = pruneObjectsEditorProps.draft

  return (
    <div className='rounded-lg border p-3'>
      <div className='mb-2 flex items-center justify-between'>
        <span className='text-sm font-medium'>{t('Object Prune Rules')}</span>
        <div className='flex items-center gap-1'>
          <span className='text-muted-foreground text-xs'>{t('Mode')}</span>
          <Button
            type='button'
            variant={draft.simpleMode ? 'default' : 'outline'}
            size='sm'
            className='h-7 text-xs'
            onClick={() =>
              pruneObjectsEditorProps.updateDraft(
                pruneObjectsEditorProps.operationId,
                { simpleMode: true }
              )
            }
          >
            {t('Simple')}
          </Button>
          <Button
            type='button'
            variant={draft.simpleMode ? 'outline' : 'default'}
            size='sm'
            className='h-7 text-xs'
            onClick={() =>
              pruneObjectsEditorProps.updateDraft(
                pruneObjectsEditorProps.operationId,
                { simpleMode: false }
              )
            }
          >
            {t('Advanced')}
          </Button>
        </div>
      </div>

      <div className='space-y-1.5'>
        <label className='text-xs font-medium'>{t('Type (common)')}</label>
        <Input
          value={draft.typeText}
          onChange={(e) =>
            pruneObjectsEditorProps.updateDraft(
              pruneObjectsEditorProps.operationId,
              { typeText: e.target.value }
            )
          }
          placeholder='redacted_thinking'
          className='h-8 text-xs'
        />
      </div>

      {draft.simpleMode ? (
        <p className='text-muted-foreground mt-2 text-xs'>
          {t('Simple mode: prune objects by type, e.g. redacted_thinking.')}
        </p>
      ) : (
        <>
          <div className='mt-3 grid gap-3 sm:grid-cols-2'>
            <div className='space-y-1'>
              <label className='text-xs font-medium'>{t('Logic')}</label>
              <Select
                items={[
                  { value: 'AND', label: t('All Must Match (AND)') },
                  { value: 'OR', label: t('Any Match (OR)') },
                ]}
                value={draft.logic}
                onValueChange={(v) =>
                  pruneObjectsEditorProps.updateDraft(
                    pruneObjectsEditorProps.operationId,
                    { logic: v || 'AND' }
                  )
                }
              >
                <SelectTrigger className='h-8 text-xs'>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent alignItemWithTrigger={false}>
                  <SelectGroup>
                    <SelectItem value='AND'>
                      {t('All Must Match (AND)')}
                    </SelectItem>
                    <SelectItem value='OR'>{t('Any Match (OR)')}</SelectItem>
                  </SelectGroup>
                </SelectContent>
              </Select>
            </div>
            <div className='space-y-1'>
              <label className='text-xs font-medium'>
                {t('Recursion Strategy')}
              </label>
              <div className='flex gap-1'>
                <Button
                  type='button'
                  variant={draft.recursive ? 'default' : 'outline'}
                  size='sm'
                  className='h-8 text-xs'
                  onClick={() =>
                    pruneObjectsEditorProps.updateDraft(
                      pruneObjectsEditorProps.operationId,
                      { recursive: true }
                    )
                  }
                >
                  {t('Recursive')}
                </Button>
                <Button
                  type='button'
                  variant={draft.recursive ? 'outline' : 'default'}
                  size='sm'
                  className='h-8 text-xs'
                  onClick={() =>
                    pruneObjectsEditorProps.updateDraft(
                      pruneObjectsEditorProps.operationId,
                      { recursive: false }
                    )
                  }
                >
                  {t('Current Level Only')}
                </Button>
              </div>
            </div>
          </div>

          <div className='bg-muted/30 mt-3 rounded-md border p-2'>
            <div className='mb-2 flex items-center justify-between'>
              <span className='text-xs font-medium'>
                {t('Additional Conditions')}
              </span>
              <Button
                type='button'
                variant='outline'
                size='sm'
                className='h-7 text-xs'
                onClick={() =>
                  pruneObjectsEditorProps.addRule(
                    pruneObjectsEditorProps.operationId
                  )
                }
              >
                <Plus className='mr-1 h-3 w-3' />
                {t('Add Condition')}
              </Button>
            </div>
            {draft.rules.length === 0 ? (
              <p className='text-muted-foreground text-xs'>
                {t(
                  'Without additional conditions, only the type above is used for pruning.'
                )}
              </p>
            ) : (
              <div className='space-y-2'>
                {draft.rules.map((rule, ruleIndex) => (
                  <div
                    key={rule.id}
                    className='bg-background rounded-md border p-2'
                  >
                    <div className='mb-1 flex items-center justify-between'>
                      <Badge variant='outline' className='text-[10px]'>
                        R{ruleIndex + 1}
                      </Badge>
                      <Button
                        type='button'
                        variant='ghost'
                        size='sm'
                        className='text-destructive hover:text-destructive h-6 text-[10px]'
                        onClick={() =>
                          pruneObjectsEditorProps.removeRule(
                            pruneObjectsEditorProps.operationId,
                            rule.id
                          )
                        }
                      >
                        <Trash2 className='mr-1 h-3 w-3' />
                        {t('Delete')}
                      </Button>
                    </div>
                    <div className='grid gap-2 sm:grid-cols-3'>
                      <div className='space-y-0.5'>
                        <label className='text-[10px] font-medium'>
                          {t('Field Path')}
                        </label>
                        <Input
                          value={rule.path}
                          onChange={(e) =>
                            pruneObjectsEditorProps.updateRule(
                              pruneObjectsEditorProps.operationId,
                              rule.id,
                              { path: e.target.value }
                            )
                          }
                          placeholder='type'
                          className='h-8 text-xs'
                        />
                      </div>
                      <div className='space-y-0.5'>
                        <label className='text-[10px] font-medium'>
                          {t('Match Mode')}
                        </label>
                        <Combobox
                          aria-label={t('Match Mode')}
                          options={CONDITION_MODE_OPTIONS.map((o) => ({
                            value: o.value,
                            label: t(o.label),
                          }))}
                          value={rule.mode}
                          onValueChange={(v) =>
                            v !== null &&
                            pruneObjectsEditorProps.updateRule(
                              pruneObjectsEditorProps.operationId,
                              rule.id,
                              { mode: v }
                            )
                          }
                          className='h-8 text-xs'
                        />
                      </div>
                      <div className='space-y-0.5'>
                        <label className='text-[10px] font-medium'>
                          {t('Match Value (optional)')}
                        </label>
                        <Input
                          aria-label={t('Match Value (optional)')}
                          value={rule.value_text}
                          disabled={Boolean(rule.value_path.trim())}
                          onChange={(e) =>
                            pruneObjectsEditorProps.updateRule(
                              pruneObjectsEditorProps.operationId,
                              rule.id,
                              { value_text: e.target.value }
                            )
                          }
                          placeholder='redacted_thinking'
                          className='h-8 text-xs'
                        />
                      </div>
                      <div className='space-y-0.5'>
                        <label
                          htmlFor={`${rule.id}-value-path`}
                          className='text-[10px] font-medium'
                        >
                          {t('Match Value Path (optional)')}
                        </label>
                        <Input
                          id={`${rule.id}-value-path`}
                          value={rule.value_path}
                          onChange={(e) =>
                            pruneObjectsEditorProps.updateRule(
                              pruneObjectsEditorProps.operationId,
                              rule.id,
                              { value_path: e.target.value }
                            )
                          }
                          placeholder='tool_choice.allowed_tools.tools.#.function.name'
                          className='h-8 text-xs'
                        />
                      </div>
                    </div>
                    <div className='mt-1.5 flex flex-wrap gap-3'>
                      <label className='flex items-center gap-1.5 text-[10px]'>
                        <Switch
                          checked={rule.invert}
                          onCheckedChange={(checked) =>
                            pruneObjectsEditorProps.updateRule(
                              pruneObjectsEditorProps.operationId,
                              rule.id,
                              { invert: checked }
                            )
                          }
                        />
                        {t('Invert match')}
                      </label>
                      <label className='flex items-center gap-1.5 text-[10px]'>
                        <Switch
                          checked={rule.pass_missing_key}
                          onCheckedChange={(checked) =>
                            pruneObjectsEditorProps.updateRule(
                              pruneObjectsEditorProps.operationId,
                              rule.id,
                              { pass_missing_key: checked }
                            )
                          }
                        />
                        {t('Pass when key is missing')}
                      </label>
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>
        </>
      )}
    </div>
  )
}

// ---------------------------------------------------------------------------
// SyncFieldsEditor
// ---------------------------------------------------------------------------

type SyncFieldsEditorProps = {
  bodyOnly?: boolean
  operationId: string
  syncFromTarget: { type: string; key: string }
  syncToTarget: { type: string; key: string }
  updateOperation: (
    operationId: string,
    patch: Partial<ParamOverrideOperation>
  ) => void
}

function SyncFieldsEditor(syncFieldsEditorProps: SyncFieldsEditorProps) {
  const { t } = useTranslation()
  const targetTypes = SYNC_TARGET_TYPE_OPTIONS.filter(
    (option) => !syncFieldsEditorProps.bodyOnly || option.value === 'json'
  )
  return (
    <div className='space-y-3'>
      <label className='text-xs font-medium'>{t('Sync Endpoints')}</label>
      <div className='grid gap-3 sm:grid-cols-2'>
        <div className='space-y-1.5'>
          <label className='text-[10px] font-medium'>
            {t('Source Endpoint')}
          </label>
          <div className='flex gap-2'>
            <Select
              items={targetTypes.map((o) => ({
                value: o.value,
                label: t(o.label),
              }))}
              value={syncFieldsEditorProps.syncFromTarget.type || 'json'}
              onValueChange={(v) =>
                v !== null &&
                syncFieldsEditorProps.updateOperation(
                  syncFieldsEditorProps.operationId,
                  {
                    from: buildSyncTargetSpec(
                      v,
                      syncFieldsEditorProps.syncFromTarget.key
                    ),
                  }
                )
              }
            >
              <SelectTrigger className='h-8 w-[110px] text-xs'>
                <SelectValue />
              </SelectTrigger>
              <SelectContent alignItemWithTrigger={false}>
                <SelectGroup>
                  {targetTypes.map((o) => (
                    <SelectItem key={o.value} value={o.value}>
                      {t(o.label)}
                    </SelectItem>
                  ))}
                </SelectGroup>
              </SelectContent>
            </Select>
            <Input
              value={syncFieldsEditorProps.syncFromTarget.key}
              onChange={(e) =>
                syncFieldsEditorProps.updateOperation(
                  syncFieldsEditorProps.operationId,
                  {
                    from: buildSyncTargetSpec(
                      syncFieldsEditorProps.syncFromTarget.type,
                      e.target.value
                    ),
                  }
                )
              }
              placeholder='session_id'
              className='h-8 text-xs'
            />
          </div>
        </div>
        <div className='space-y-1.5'>
          <label className='text-[10px] font-medium'>
            {t('Target Endpoint')}
          </label>
          <div className='flex gap-2'>
            <Select
              items={targetTypes.map((o) => ({
                value: o.value,
                label: t(o.label),
              }))}
              value={syncFieldsEditorProps.syncToTarget.type || 'json'}
              onValueChange={(v) =>
                v !== null &&
                syncFieldsEditorProps.updateOperation(
                  syncFieldsEditorProps.operationId,
                  {
                    to: buildSyncTargetSpec(
                      v,
                      syncFieldsEditorProps.syncToTarget.key
                    ),
                  }
                )
              }
            >
              <SelectTrigger className='h-8 w-[110px] text-xs'>
                <SelectValue />
              </SelectTrigger>
              <SelectContent alignItemWithTrigger={false}>
                <SelectGroup>
                  {targetTypes.map((o) => (
                    <SelectItem key={o.value} value={o.value}>
                      {t(o.label)}
                    </SelectItem>
                  ))}
                </SelectGroup>
              </SelectContent>
            </Select>
            <Input
              value={syncFieldsEditorProps.syncToTarget.key}
              onChange={(e) =>
                syncFieldsEditorProps.updateOperation(
                  syncFieldsEditorProps.operationId,
                  {
                    to: buildSyncTargetSpec(
                      syncFieldsEditorProps.syncToTarget.type,
                      e.target.value
                    ),
                  }
                )
              }
              placeholder='prompt_cache_key'
              className='h-8 text-xs'
            />
          </div>
        </div>
      </div>
      <div className='flex flex-wrap gap-1'>
        {[
          {
            label: 'header:session_id -> json:prompt_cache_key',
            from: 'header:session_id',
            to: 'json:prompt_cache_key',
          },
          {
            label: 'json:prompt_cache_key -> header:session_id',
            from: 'json:prompt_cache_key',
            to: 'header:session_id',
          },
        ].map((preset) => (
          <Button
            key={preset.label}
            type='button'
            variant='outline'
            size='sm'
            className='h-6 text-[10px]'
            onClick={() =>
              syncFieldsEditorProps.updateOperation(
                syncFieldsEditorProps.operationId,
                { from: preset.from, to: preset.to }
              )
            }
          >
            {preset.label}
          </Button>
        ))}
      </div>
    </div>
  )
}
