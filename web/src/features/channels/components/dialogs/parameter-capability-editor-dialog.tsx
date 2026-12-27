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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import {
  Check,
  CircleAlert,
  FlaskConical,
  Plus,
  Search,
  Trash2,
} from '@/components/icons'
import { JsonCodeEditor } from '@/components/json-code-editor'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import {
  Field,
  FieldDescription,
  FieldGroup,
  FieldLabel,
  FieldTitle,
} from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  InputGroup,
  InputGroupAddon,
  InputGroupInput,
} from '@/components/ui/input-group'
import { ScrollArea } from '@/components/ui/scroll-area'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { TableCell, TableRow } from '@/components/ui/table'
import { TabsContent } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import {
  evaluateParameterCapabilities,
  capabilityLabel,
  hasMediaCapability,
  IMAGE_INPUT_CAPABILITY,
  imageFormatLabels,
  inputConversionLabel,
  isBillingSensitiveParameter,
  isMediaCapabilityPath,
  PARAMETER_CAPABILITY_CATALOG,
  REQUEST_BODY_SIZE_CAPABILITY,
  VIDEO_INPUT_CAPABILITY,
  parseParameterCapabilityConfig,
  parseParameterCapabilityConfigStrict,
  resolveParameterCapabilities,
  stringifyParameterCapabilityConfig,
  validateParameterCapabilityConfig,
  type CapabilityEvaluation,
  type ParameterCapabilityConfigError,
} from '../../lib/parameter-capabilities'
import type { TemplateContext } from '../../lib/parameter-capability-templates'
import type {
  ModelParameterCapabilityRule,
  ParameterCapability,
  ParameterCapabilityAction,
  ParameterCapabilityConfig,
  ParameterPolicyScope,
} from '../../types'
import { ACTION_OPTIONS } from '../parameter-view'
import { ParameterCapabilityTemplatePanel } from './parameter-capability-template-panel'
import {
  ParameterEditor,
  ParameterTable,
  ParameterPreview,
  type ParameterField,
  type ParameterNavigation,
} from './parameter-editor'

export interface ParameterCapabilityEditorDialogProps extends TemplateContext {
  navigation?: ParameterNavigation
  open: boolean
  value: string
  paramOverrideConfigured: boolean
  modelScope?: boolean
  userScope?: boolean
  policyScope?: ParameterPolicyScope
  onOpenChange: (open: boolean) => void
  onSave: (value: string) => void
}

type ScopeSelection = { type: 'default' } | { type: 'rule'; index: number }
type EditorTab = 'capabilities' | 'json' | 'validation' | 'templates'

const PARAMETER_CAPABILITY_JSON_PLACEHOLDER = JSON.stringify(
  {
    defaults: {},
    rules: [
      {
        name: 'Model constraints',
        selector: { type: 'exact', value: 'model-name' },
        parameters: {
          tools: {
            supported: false,
            on_violation: 'reject',
            participate_in_selection: true,
          },
        },
      },
    ],
  },
  null,
  2
)

const SUPPORT_OPTIONS = [
  { value: 'inherit', label: 'Inherit' },
  { value: 'supported', label: 'Supported' },
  { value: 'unsupported', label: 'Unsupported' },
] as const

const SELECTION_OPTIONS = [
  { value: 'inherit', label: 'Inherit' },
  { value: 'enabled', label: 'Use for channel selection' },
  { value: 'disabled', label: 'Do not use for channel selection' },
] as const

export function ParameterCapabilityEditorDialog(
  props: ParameterCapabilityEditorDialogProps
) {
  if (!props.open) return null
  return (
    <ParameterCapabilityEditorSession
      key={props.value}
      navigation={props.navigation}
      value={props.value}
      models={props.models}
      channelType={props.channelType}
      pluginKeys={props.pluginKeys}
      paramOverrideConfigured={props.paramOverrideConfigured}
      modelScope={props.modelScope}
      userScope={props.userScope}
      policyScope={props.policyScope}
      onOpenChange={props.onOpenChange}
      onSave={props.onSave}
    />
  )
}

function ParameterCapabilityEditorSession(
  props: Omit<ParameterCapabilityEditorDialogProps, 'open'>
) {
  const { t } = useTranslation()
  const [initial] = useState(() =>
    parseParameterCapabilityConfigStrict(props.value, props.policyScope)
  )
  const [config, setConfig] = useState<ParameterCapabilityConfig>(() =>
    initial.success ? initial.config : parseParameterCapabilityConfig('')
  )
  const [activeTab, setActiveTab] = useState<EditorTab>(
    initial.success ? 'capabilities' : 'json'
  )
  const [jsonDraft, setJsonDraft] = useState(props.value)
  const pick = props.navigation?.initialSelection
  const capability = pick && 'path' in pick ? pick : undefined
  const [selectedPath, setSelectedPath] = useState(capability?.path ?? '')
  const [selection, setSelection] = useState<ScopeSelection>(
    capability?.ruleIndex === undefined
      ? { type: 'default' }
      : { type: 'rule', index: capability.ruleIndex }
  )
  const [parameterSearch, setParameterSearch] = useState('')
  const [customParameter, setCustomParameter] = useState('')

  const validate = (value: ParameterCapabilityConfig) =>
    validateParameterCapabilityConfig(
      value,
      props.userScope,
      props.policyScope,
      props.models
    )
  const errors = validate(config)
  const jsonParseResult = parseParameterCapabilityConfigStrict(
    jsonDraft,
    props.policyScope
  )
  const jsonConfigErrors = jsonParseResult.success
    ? validate(jsonParseResult.config)
    : []
  let jsonErrorMessage = ''
  if (!jsonParseResult.success) {
    jsonErrorMessage =
      jsonParseResult.error === 'invalid_json'
        ? t('Invalid JSON')
        : t('Parameter capability JSON does not match the expected structure.')
  }
  let displayedErrorCount = errors.length
  if (activeTab === 'json') {
    displayedErrorCount = jsonParseResult.success ? jsonConfigErrors.length : 1
  }
  const errorKeyCounts = new Map<string, number>()
  const jsonErrorKeyCounts = new Map<string, number>()
  const rules = config.rules || []
  const selectedRule =
    selection.type === 'rule' ? rules[selection.index] : undefined
  const selectedParameters =
    selection.type === 'default'
      ? config.defaults || {}
      : selectedRule?.parameters || {}
  const previewModel =
    selectedRule?.selector.value || props.models[0] || 'model-name'
  const resolved = resolveParameterCapabilities(config, previewModel)

  const catalogPaths = PARAMETER_CAPABILITY_CATALOG.map((item) => item.path)
  const catalog = props.policyScope
    ? [
        IMAGE_INPUT_CAPABILITY,
        VIDEO_INPUT_CAPABILITY,
        ...catalogPaths.filter((path) => !isMediaCapabilityPath(path)),
        ...Object.keys(resolved).filter(isMediaCapabilityPath),
      ]
    : catalogPaths
  const parameterPaths = [
    ...new Set([...Object.keys(selectedParameters), ...catalog]),
  ]
  const parameterQuery = parameterSearch.trim().toLowerCase()
  const visibleParameters = parameterQuery
    ? parameterPaths.filter(
        (path) =>
          path.toLowerCase().includes(parameterQuery) ||
          capabilityLabel(path, t).toLowerCase().includes(parameterQuery)
      )
    : parameterPaths

  const path = visibleParameters.includes(selectedPath)
    ? selectedPath
    : visibleParameters[0]
  const previewCapability =
    selectedParameters[path] ?? resolved[path]?.capability
  const columns: [string, string][] = [
    [t('Parameter'), 'w-[34%]'],
    [t('Support status'), 'w-[16%]'],
    [t('Constraints'), ''],
  ]
  if (!props.policyScope) columns.push([t('On violation'), 'w-[19%]'])
  const showSelection = !props.policyScope || props.policyScope === 'channel'
  const legacyChannel =
    !props.policyScope && !props.modelScope && !props.userScope
  if (showSelection) columns.push([t('Selection'), 'w-[10%]'])
  function updateSelectedParameters(
    nextParameters: Record<string, ParameterCapability>
  ): void {
    setConfig((current) => {
      if (selection.type === 'default') {
        return { ...current, defaults: nextParameters }
      }
      const nextRules = [...(current.rules || [])]
      const rule = nextRules[selection.index]
      if (!rule) return current
      nextRules[selection.index] = { ...rule, parameters: nextParameters }
      return { ...current, rules: nextRules }
    })
  }

  function updateCapability(
    path: string,
    capability: ParameterCapability | null
  ): void {
    const nextParameters = { ...selectedParameters, [path]: capability ?? {} }
    if (!capability) delete nextParameters[path]
    updateSelectedParameters(nextParameters)
  }

  function updateSelectedRule(
    patch: Partial<ModelParameterCapabilityRule>
  ): void {
    if (selection.type !== 'rule') return
    setConfig((current) => {
      const nextRules = [...(current.rules || [])]
      const rule = nextRules[selection.index]
      if (!rule) return current
      nextRules[selection.index] = { ...rule, ...patch }
      return { ...current, rules: nextRules }
    })
  }

  function addRule(type: 'pattern' | 'exact'): void {
    const existingExactModels = new Set(
      rules
        .filter((rule) => rule.selector.type === 'exact')
        .map((rule) => rule.selector.value)
    )
    const exactModel =
      props.models.find((model) => !existingExactModels.has(model)) ||
      props.models[0] ||
      ''
    const nextRule: ModelParameterCapabilityRule = {
      name: '',
      selector: {
        type,
        value: type === 'exact' ? exactModel : '*',
      },
      parameters: {},
    }
    const nextRules = [...rules, nextRule]
    setConfig((current) => ({ ...current, rules: nextRules }))
    setParameterSearch('')
    setSelectedPath('')
    setSelection({ type: 'rule', index: nextRules.length - 1 })
  }

  function deleteSelectedRule(): void {
    if (selection.type !== 'rule') return
    setConfig((current) => ({
      ...current,
      rules: (current.rules || []).filter(
        (_, index) => index !== selection.index
      ),
    }))
    setSelection({ type: 'default' })
  }

  function handleSave(next?: ParameterField): void {
    let nextConfig = config
    if (activeTab === 'json') {
      if (!jsonParseResult.success) {
        toast.error(jsonErrorMessage)
        return
      }
      nextConfig = jsonParseResult.config
    }

    if (validate(nextConfig).length > 0) {
      toast.error(t('Fix parameter capability errors before saving.'))
      return
    }
    let value = stringifyParameterCapabilityConfig(nextConfig)
    if (
      props.navigation &&
      initial.success &&
      value === stringifyParameterCapabilityConfig(initial.config)
    ) {
      value = props.value
    }
    if (next && props.navigation) {
      props.navigation.onSwitch(next, value)
      return
    }
    props.onSave(value)
    if (!props.navigation) props.onOpenChange(false)
  }

  function handleTabChange(value: string): void {
    const nextTab = value as EditorTab
    if (nextTab === 'json') {
      if (activeTab !== 'json') {
        setJsonDraft(stringifyParameterCapabilityConfig(config))
      }
      setActiveTab(nextTab)
      return
    }

    if (activeTab === 'json') {
      if (!jsonParseResult.success) {
        toast.error(jsonErrorMessage)
        return
      }
      setConfig(jsonParseResult.config)
      setSelection({ type: 'default' })
      setSelectedPath('')
      setParameterSearch('')
    }
    setActiveTab(nextTab)
  }

  function addCustomParameter(): void {
    const path = customParameter.trim()
    if (!path || Object.hasOwn(selectedParameters, path)) return
    updateCapability(
      path,
      isMediaCapabilityPath(path)
        ? {
            supported: true,
            ...(legacyChannel && { participate_in_selection: true }),
          }
        : newCapability(path, props.policyScope)
    )
    setSelectedPath(path)
    setParameterSearch('')
    setCustomParameter('')
  }

  const showScopes = !props.userScope || rules.length > 0
  let defaultLabel = props.modelScope
    ? t('Model default')
    : t('Channel default')
  let description = props.modelScope
    ? t('Configure defaults inherited by all channels for this public model.')
    : t(
        'Configure channel defaults, model family rules, and exact model overrides.'
      )
  if (props.userScope) {
    defaultLabel = t('User override')
    description = t(
      'A user rule replaces the entire rule for that parameter. Other parameters keep their model and channel settings.'
    )
  }
  if (props.policyScope) {
    description =
      props.policyScope === 'channel'
        ? t(
            'Selection checks the normalized request. Final validation checks the outgoing request after channel overrides.'
          )
        : t(
            'Admission checks the original request before model and user overrides.'
          )
  }
  return (
    <ParameterEditor
      open
      onOpenChange={props.onOpenChange}
      navigation={props.navigation}
      heading={
        props.modelScope || props.userScope
          ? t('Model capabilities')
          : t('Channel capabilities')
      }
      title={
        props.userScope
          ? t('User parameter capabilities')
          : t('Model Parameter Capabilities')
      }
      description={description}
      onSubmit={handleSave}
      mode={activeTab}
      onModeChange={handleTabChange}
      capabilityTabs={
        props.userScope || props.policyScope ? 'basic' : 'extended'
      }
      status={
        displayedErrorCount > 0 ? (
          <Badge variant='destructive'>
            {t('{{count}} configuration error(s)', {
              count: displayedErrorCount,
            })}
          </Badge>
        ) : undefined
      }
    >
      {props.paramOverrideConfigured && !props.policyScope && (
        <div className='flex shrink-0 items-center gap-1.5 border-b bg-amber-500/5 px-3 py-1.5 text-xs'>
          <CircleAlert className='size-4 shrink-0 text-amber-600' />
          {t('Request body overrides run before the final capability check.')}
        </div>
      )}

      <TabsContent value='templates' className='min-h-0 overflow-hidden'>
        <ParameterCapabilityTemplatePanel
          legacyChannel={legacyChannel}
          models={props.models}
          channelType={props.channelType}
          pluginKeys={props.pluginKeys}
          config={config}
          onApply={(nextConfig) => {
            setConfig(nextConfig)
            setSelectedPath('')
            setParameterSearch('')
            setSelection({ type: 'default' })
            setActiveTab('capabilities')
          }}
        />
      </TabsContent>
      <TabsContent value='capabilities' className='min-h-0 overflow-hidden'>
        <div className='flex h-full min-h-0 flex-col'>
          {props.userScope && !showScopes && (
            <div className='text-muted-foreground shrink-0 truncate border-b px-3 py-1.5 text-xs'>
              {defaultLabel} · {props.models[0]}
            </div>
          )}
          {showScopes && (
            <div className='flex shrink-0 items-center gap-1 overflow-x-auto border-b px-3 py-2'>
              <Button
                type='button'
                size='sm'
                variant={selection.type === 'default' ? 'secondary' : 'ghost'}
                aria-pressed={selection.type === 'default'}
                onClick={() => {
                  setSelection({ type: 'default' })
                  setSelectedPath('')
                  setParameterSearch('')
                }}
              >
                {defaultLabel}
              </Button>
              {!!rules.length && (
                <Combobox
                  className='h-8 w-48 shrink-0'
                  aria-label={t('Model rules')}
                  placeholder={t('Model rules')}
                  options={rules.map((rule, i) => ({
                    value: String(i),
                    label: `${rule.name || rule.selector.value || t('Untitled rule')} · ${formatNumber(Object.keys(rule.parameters).length)}`,
                  }))}
                  value={
                    selection.type === 'rule' ? String(selection.index) : null
                  }
                  onValueChange={(value) => {
                    if (value === null) return
                    setSelection({ type: 'rule', index: Number(value) })
                    setSelectedPath('')
                    setParameterSearch('')
                  }}
                />
              )}
              <Button
                type='button'
                variant='ghost'
                size='sm'
                onClick={() => addRule('pattern')}
              >
                <Plus />
                {t('Pattern')}
              </Button>
              <Button
                type='button'
                variant='ghost'
                size='sm'
                onClick={() => addRule('exact')}
              >
                <Plus />
                {t('Model')}
              </Button>
              <span
                className='text-muted-foreground ml-auto hidden truncate text-xs lg:block'
                title={t(
                  'Exact model overrides take precedence over pattern rules.'
                )}
              >
                {t('Effective preview for')} {previewModel} ·{' '}
                {t('{{count}} effective parameter(s)', {
                  count: Object.keys(resolved).length,
                })}
              </span>
            </div>
          )}
          {selection.type === 'rule' && (
            <div className='shrink-0 border-b p-2'>
              <RuleEditorHeader
                rule={selectedRule}
                models={props.models}
                onChange={updateSelectedRule}
                onDelete={deleteSelectedRule}
              />
            </div>
          )}
          {errors.length > 0 && (
            <Alert
              variant='destructive'
              className='max-h-24 shrink-0 overflow-auto rounded-none'
            >
              <CircleAlert />
              <AlertTitle>{t('Configuration needs attention')}</AlertTitle>
              <AlertDescription>
                {errors.map((error) => {
                  const baseKey = `${error.code}:${error.scope}:${error.path}`
                  const occurrence = (errorKeyCounts.get(baseKey) || 0) + 1
                  errorKeyCounts.set(baseKey, occurrence)
                  return (
                    <div key={`${baseKey}:${occurrence}`}>
                      <CapabilityConfigErrorMessage error={error} />
                    </div>
                  )
                })}
              </AlertDescription>
            </Alert>
          )}

          <div className='grid min-h-0 flex-1 grid-rows-[40%_1fr] lg:grid-cols-[56%_44%] lg:grid-rows-1'>
            <div className='flex min-h-0 min-w-0 flex-col border-r border-b lg:border-b-0'>
              <div className='flex shrink-0 items-center gap-2 border-b px-3 py-2.5'>
                <InputGroup className='h-8 min-w-0 flex-1'>
                  <InputGroupAddon>
                    <Search />
                  </InputGroupAddon>
                  <InputGroupInput
                    value={parameterSearch}
                    onChange={(event) => setParameterSearch(event.target.value)}
                    placeholder={t('Search parameters')}
                    aria-label={t('Search parameters')}
                  />
                </InputGroup>
                <Input
                  className='h-8 w-[38%] rounded-md text-xs'
                  aria-label={t('Custom parameter path')}
                  placeholder={t('Custom parameter path')}
                  value={customParameter}
                  onChange={(event) => setCustomParameter(event.target.value)}
                  onKeyDown={(event) => {
                    if (event.key === 'Enter') {
                      event.preventDefault()
                      addCustomParameter()
                    }
                  }}
                />
                <Button
                  type='button'
                  onClick={addCustomParameter}
                  disabled={
                    !customParameter.trim() ||
                    Object.hasOwn(selectedParameters, customParameter.trim())
                  }
                >
                  <Plus />
                  {t('Add')}
                </Button>
              </div>
              <ParameterTable
                label={
                  props.modelScope || props.userScope
                    ? t('Model capabilities')
                    : t('Channel capabilities')
                }
                columns={columns}
              >
                {visibleParameters.map((item) => {
                  const configured = selectedParameters[item]
                  const effective = resolved[item]?.capability
                  const value = configured ?? effective
                  const action = ACTION_OPTIONS.find(
                    (option) =>
                      option.value === (value?.on_violation ?? 'reject')
                  )
                  let support = t('Inherit')
                  if (props.userScope && !isMediaCapabilityPath(item)) {
                    support = t('Not set')
                  }
                  if (value?.supported !== undefined) {
                    support = value.supported
                      ? t('Supported')
                      : t('Unsupported')
                  }
                  const showLimits =
                    value &&
                    (value.media ||
                      value.transform ||
                      value.min !== undefined ||
                      value.max !== undefined ||
                      value.required ||
                      value.non_empty ||
                      value.allowed_values?.length)
                  return (
                    <TableRow
                      key={item}
                      aria-selected={item === path}
                      onClick={() => setSelectedPath(item)}
                      className={cn(!configured && 'text-muted-foreground')}
                    >
                      <TableCell title={item}>
                        <Button
                          type='button'
                          variant='ghost'
                          className='h-7 w-full justify-start rounded-md px-0 text-left'
                          aria-pressed={item === path}
                          onClick={() => setSelectedPath(item)}
                        >
                          <span className='truncate font-mono!'>
                            {capabilityLabel(item, t)}
                          </span>
                        </Button>
                      </TableCell>
                      <TableCell title={support}>
                        <span
                          className={cn(
                            'rounded px-1.5 py-1',
                            value?.supported === true &&
                              'bg-emerald-500/10 text-emerald-700 dark:text-emerald-300',
                            value?.supported === false &&
                              'bg-rose-500/10 text-rose-700 dark:text-rose-300'
                          )}
                        >
                          {support}
                        </span>
                      </TableCell>
                      <TableCell>
                        {showLimits && value ? (
                          <CapabilitySummary capability={value} />
                        ) : (
                          '—'
                        )}
                      </TableCell>
                      {!props.policyScope && (
                        <TableCell>
                          {value && action ? t(action.label) : '—'}
                        </TableCell>
                      )}
                      {showSelection && (
                        <TableCell>
                          {value?.participate_in_selection ||
                          (props.policyScope === 'channel' &&
                            isMediaCapabilityPath(item) &&
                            value?.supported !== undefined) ? (
                            <Check
                              className='text-primary size-4'
                              aria-label={t('Enabled')}
                            />
                          ) : (
                            '—'
                          )}
                        </TableCell>
                      )}
                    </TableRow>
                  )
                })}
                {!visibleParameters.length && (
                  <TableRow>
                    <TableCell colSpan={columns.length}>
                      {t('No results found')}
                    </TableCell>
                  </TableRow>
                )}
              </ParameterTable>
            </div>
            <div
              className='bg-muted/15 min-h-0 min-w-0 space-y-3 overflow-auto p-4'
              key={path}
            >
              {path && (
                <>
                  <ParameterCapabilityRow
                    defaultSource={defaultLabel}
                    legacyChannel={legacyChannel}
                    userScope={props.userScope}
                    policyScope={props.policyScope}
                    path={path}
                    configured={selectedParameters[path]}
                    effective={resolved[path]}
                    onChange={(value) => {
                      setSelectedPath(path)
                      updateCapability(path, value)
                    }}
                  />
                  {previewCapability && (
                    <ParameterPreview
                      value={JSON.stringify(
                        { [path]: previewCapability },
                        null,
                        2
                      )}
                    />
                  )}
                </>
              )}
            </div>
          </div>
        </div>
      </TabsContent>

      <TabsContent
        value='json'
        className='flex min-h-0 flex-col overflow-auto p-5'
      >
        <JsonCodeEditor
          value={jsonDraft}
          onChange={setJsonDraft}
          placeholder={
            props.policyScope
              ? '{"defaults": {"$request.image_input": {"supported": true}, "$request.video_input": {"supported": false}}}'
              : PARAMETER_CAPABILITY_JSON_PLACEHOLDER
          }
          className='flex min-h-40 flex-1 flex-col'
          heightClassName='min-h-0 flex-1'
          aria-invalid={
            Boolean(jsonErrorMessage) || jsonConfigErrors.length > 0
          }
          ariaLabel={
            props.userScope
              ? t('User parameter capabilities')
              : t('Model Parameter Capabilities JSON')
          }
        />
        <p className='text-muted-foreground mt-2 text-xs'>
          {t('Edit JSON text directly. Format will be validated on save.')}
        </p>
        {jsonErrorMessage && (
          <p className='text-destructive mt-2 text-sm'>{jsonErrorMessage}</p>
        )}
        {jsonParseResult.success && jsonConfigErrors.length > 0 && (
          <Alert variant='destructive' className='mt-3'>
            <CircleAlert aria-hidden='true' />
            <AlertTitle>
              {t('{{count}} configuration error(s)', {
                count: jsonConfigErrors.length,
              })}
            </AlertTitle>
            <AlertDescription>
              <ul className='list-disc space-y-1 pl-4'>
                {jsonConfigErrors.map((error) => {
                  const baseKey = `${error.code}:${error.scope}:${error.path}`
                  const occurrence = (jsonErrorKeyCounts.get(baseKey) || 0) + 1
                  jsonErrorKeyCounts.set(baseKey, occurrence)
                  return (
                    <li key={`${baseKey}:${occurrence}`}>
                      <CapabilityConfigErrorMessage error={error} />
                    </li>
                  )
                })}
              </ul>
            </AlertDescription>
          </Alert>
        )}
      </TabsContent>

      <TabsContent value='validation' className='min-h-0 overflow-hidden'>
        <CapabilityValidationPanel config={config} models={props.models} />
      </TabsContent>
    </ParameterEditor>
  )
}

function RuleEditorHeader(props: {
  rule?: ModelParameterCapabilityRule
  models: string[]
  onChange: (patch: Partial<ModelParameterCapabilityRule>) => void
  onDelete: () => void
}) {
  const { t } = useTranslation()
  if (!props.rule) return null
  const selectorTypeItems = [
    { value: 'pattern', label: t('Model pattern') },
    { value: 'exact', label: t('Exact model') },
  ]
  return (
    <FieldGroup className='gap-3'>
      <div className='grid grid-cols-2 items-end gap-2 sm:grid-cols-[1fr_155px_1fr_auto]'>
        <Field>
          <FieldLabel htmlFor='capability-rule-name'>
            {t('Rule name')}
          </FieldLabel>
          <Input
            id='capability-rule-name'
            value={props.rule.name || ''}
            onChange={(event) => props.onChange({ name: event.target.value })}
            placeholder={t('Optional display name')}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor='capability-selector-type'>
            {t('Selector type')}
          </FieldLabel>
          <Select
            items={selectorTypeItems}
            value={props.rule.selector.type}
            onValueChange={(value) =>
              props.onChange({
                selector: {
                  ...props.rule?.selector,
                  type: (value || 'pattern') as 'pattern' | 'exact',
                  value: props.rule?.selector.value || '',
                },
              })
            }
          >
            <SelectTrigger id='capability-selector-type' className='w-full'>
              <SelectValue />
            </SelectTrigger>
            <SelectContent alignItemWithTrigger={false}>
              <SelectGroup>
                {selectorTypeItems.map((item) => (
                  <SelectItem key={item.value} value={item.value}>
                    {item.label}
                  </SelectItem>
                ))}
              </SelectGroup>
            </SelectContent>
          </Select>
        </Field>
        <Field>
          <FieldLabel htmlFor='capability-selector-value'>
            {props.rule.selector.type === 'exact'
              ? t('Upstream model')
              : t('Model pattern')}
          </FieldLabel>
          {props.rule.selector.type === 'exact' && props.models.length > 0 ? (
            <Combobox
              id='capability-selector-value'
              options={props.models.map((model) => ({
                value: model,
                label: model,
              }))}
              value={props.rule.selector.value}
              onValueChange={(value) =>
                props.onChange({
                  selector: {
                    ...props.rule?.selector,
                    type: 'exact',
                    value: value || '',
                  },
                })
              }
              allowCustomValue
              openOnFocus
              showAllOptionsOnFocus
              placeholder={t('Model name')}
              className='w-full'
            />
          ) : (
            <Input
              id='capability-selector-value'
              value={props.rule.selector.value}
              onChange={(event) =>
                props.onChange({
                  selector: {
                    ...props.rule?.selector,
                    type: props.rule?.selector.type || 'pattern',
                    value: event.target.value,
                  },
                })
              }
              placeholder='gpt-5*'
            />
          )}
        </Field>
        <Button
          type='button'
          variant='ghost'
          size='icon'
          onClick={props.onDelete}
          aria-label={t('Delete rule')}
        >
          <Trash2 aria-hidden='true' />
        </Button>
      </div>
    </FieldGroup>
  )
}

function newCapability(
  path: string,
  scope?: ParameterPolicyScope
): ParameterCapability {
  const capability: ParameterCapability = scope
    ? {}
    : { on_violation: 'reject' }
  if (
    path === REQUEST_BODY_SIZE_CAPABILITY &&
    (!scope || scope === 'channel')
  ) {
    capability.participate_in_selection = true
  }
  return capability
}

function ParameterCapabilityRow(props: {
  defaultSource: string
  legacyChannel: boolean
  userScope?: boolean
  policyScope?: ParameterPolicyScope
  path: string
  configured?: ParameterCapability
  effective?: { capability: ParameterCapability; source: string }
  onChange: (capability: ParameterCapability | null) => void
}) {
  const { t } = useTranslation()
  const capability = props.configured ?? {}
  const media =
    hasMediaCapability(props.path, props.effective?.capability) ||
    hasMediaCapability(props.path, props.configured)
  const defaultSource = props.defaultSource
  const isRequestBodySize = props.path === REQUEST_BODY_SIZE_CAPABILITY
  if (!props.configured && !media) {
    return (
      <div className='flex items-center gap-3 rounded-lg border px-4 py-3'>
        <div className='min-w-0 flex-1'>
          <div className='font-mono text-sm wrap-anywhere'>{props.path}</div>
          <div className='text-muted-foreground text-xs'>
            {props.effective
              ? t('Inherited from {{source}}', {
                  source:
                    props.effective.source === 'Channel default'
                      ? defaultSource
                      : props.effective.source,
                })
              : t('No constraint configured')}
          </div>
        </div>
        {props.effective && (
          <CapabilitySummary capability={props.effective.capability} />
        )}
        <Button
          type='button'
          variant='outline'
          size='sm'
          onClick={() =>
            props.onChange(newCapability(props.path, props.policyScope))
          }
        >
          {t('Override')}
        </Button>
      </div>
    )
  }

  let supportValue = 'inherit'
  if (capability.supported !== undefined) {
    supportValue = capability.supported ? 'supported' : 'unsupported'
  }
  const unset = props.userScope && !media ? t('Not set') : t('Inherit')
  const supportItems = SUPPORT_OPTIONS.map((option) => ({
    value: option.value,
    label: option.value === 'inherit' ? unset : t(option.label),
  }))
  const supportField = (
    <Field className={props.policyScope ? 'col-span-2' : undefined}>
      <FieldLabel htmlFor={`${props.path}-support`}>
        {t('Support status')}
      </FieldLabel>
      <Select
        items={supportItems}
        value={supportValue}
        onValueChange={(value) => {
          if (!value) return
          const supported =
            value === 'inherit' ? undefined : value === 'supported'
          if (!media) {
            props.onChange({ ...capability, supported })
            return
          }
          if (props.policyScope) {
            props.onChange(supported === undefined ? null : { supported })
            return
          }
          // V1 still needs its selection flag. Preserve existing flags and
          // conversions verbatim when editing the support status.
          const next = { ...capability, supported }
          if (supported === undefined) {
            delete next.supported
            if (
              !Object.keys(next).length ||
              (props.legacyChannel &&
                next.participate_in_selection === true &&
                Object.keys(next).length === 1)
            ) {
              props.onChange(null)
              return
            }
          } else if (props.legacyChannel && !props.configured) {
            next.participate_in_selection = true
          }
          props.onChange(next)
        }}
      >
        <SelectTrigger id={`${props.path}-support`} className='w-full'>
          <SelectValue />
        </SelectTrigger>
        <SelectContent alignItemWithTrigger={false}>
          <SelectGroup>
            {supportItems.map((item) => (
              <SelectItem key={item.value} value={item.value}>
                {item.label}
              </SelectItem>
            ))}
          </SelectGroup>
        </SelectContent>
      </Select>
    </Field>
  )
  if (media) {
    return (
      <FieldGroup className='gap-3'>
        <FieldTitle>{capabilityLabel(props.path, t)}</FieldTitle>
        {supportField}
        {props.effective && !props.configured && (
          <FieldDescription>
            {t('Inherited from {{source}}', {
              source:
                props.effective.source === 'Channel default'
                  ? defaultSource
                  : props.effective.source,
            })}
          </FieldDescription>
        )}
        <FieldDescription>
          {props.policyScope
            ? t(
                'Configure image and video conversions in channel parameter overrides.'
              )
            : t(
                'V1 media settings are preserved. Migrate to parameter policy V2 to configure conversions in channel overrides.'
              )}
        </FieldDescription>
      </FieldGroup>
    )
  }
  const actionItems = ACTION_OPTIONS.map((option) => ({
    value: option.value,
    label: t(option.label),
  }))
  const presenceItems = [
    { value: 'inherit', label: unset },
    { value: 'enabled', label: t('Enabled') },
    { value: 'disabled', label: t('Disabled') },
  ]
  const selectionItems = SELECTION_OPTIONS.map((option) => ({
    value: option.value,
    label: option.value === 'inherit' ? unset : t(option.label),
  }))
  const transformItems = [
    { value: 'inherit', label: unset },
    { value: 'none', label: t('No conversion') },
    { value: 'audio_url_to_base64', label: t('Audio URL to Base64') },
  ]
  let selectionValue = 'inherit'
  if (capability.participate_in_selection !== undefined) {
    selectionValue = capability.participate_in_selection
      ? 'enabled'
      : 'disabled'
  }
  return (
    <div className='flex min-w-0 flex-col gap-3'>
      <div className='flex items-center gap-3'>
        <div className='min-w-0 flex-1'>
          <div className='font-mono text-sm font-medium wrap-anywhere'>
            {props.path}
          </div>
          <div className='text-muted-foreground text-xs'>
            {props.effective
              ? t('Effective source: {{source}}', {
                  source:
                    props.effective.source === 'Channel default'
                      ? defaultSource
                      : props.effective.source,
                })
              : t('Scope override')}
          </div>
        </div>
        <Button
          type='button'
          variant='ghost'
          size='icon-sm'
          onClick={() => props.onChange(null)}
          aria-label={t('Remove override')}
        >
          <Trash2 aria-hidden='true' />
        </Button>
      </div>
      <FieldGroup className='grid grid-cols-2 gap-2.5 [&_[data-slot=field-description]]:text-xs [&_[data-slot=field-label]]:text-xs [&_[data-slot=field]]:min-w-0 [&_[data-slot=field]]:gap-1 [&_button]:rounded-md [&_input]:rounded-md'>
        {!isRequestBodySize && supportField}
        {!props.policyScope && (
          <Field className={isRequestBodySize ? 'col-span-2' : undefined}>
            <FieldLabel htmlFor={`${props.path}-action`}>
              {t('On violation')}
            </FieldLabel>
            <Select
              items={actionItems}
              value={capability.on_violation || 'reject'}
              onValueChange={(value) =>
                props.onChange({
                  ...capability,
                  on_violation: (value ||
                    'reject') as ParameterCapabilityAction,
                })
              }
            >
              <SelectTrigger id={`${props.path}-action`} className='w-full'>
                <SelectValue />
              </SelectTrigger>
              <SelectContent alignItemWithTrigger={false}>
                <SelectGroup>
                  {actionItems.map((item) => (
                    <SelectItem
                      key={item.value}
                      value={item.value}
                      disabled={
                        (isBillingSensitiveParameter(
                          props.path,
                          props.userScope
                        ) ||
                          !!capability.media ||
                          isRequestBodySize ||
                          capability.required === true ||
                          capability.non_empty === true) &&
                        item.value !== 'reject'
                      }
                    >
                      {item.label}
                    </SelectItem>
                  ))}
                </SelectGroup>
              </SelectContent>
            </Select>
          </Field>
        )}
        <Field>
          <FieldLabel htmlFor={`${props.path}-min`}>{t('Minimum')}</FieldLabel>
          <Input
            id={`${props.path}-min`}
            type='number'
            inputMode='decimal'
            step={isRequestBodySize ? 1 : 'any'}
            value={capability.min ?? ''}
            onChange={(event) =>
              props.onChange({
                ...capability,
                min:
                  event.target.value === ''
                    ? undefined
                    : Number(event.target.value),
              })
            }
            className='[appearance:textfield] [&::-webkit-inner-spin-button]:appearance-none [&::-webkit-outer-spin-button]:appearance-none'
          />
        </Field>
        <Field>
          <FieldLabel htmlFor={`${props.path}-max`}>{t('Maximum')}</FieldLabel>
          <Input
            id={`${props.path}-max`}
            type='number'
            inputMode='decimal'
            step={isRequestBodySize ? 1 : 'any'}
            value={capability.max ?? ''}
            onChange={(event) =>
              props.onChange({
                ...capability,
                max:
                  event.target.value === ''
                    ? undefined
                    : Number(event.target.value),
              })
            }
            className='[appearance:textfield] [&::-webkit-inner-spin-button]:appearance-none [&::-webkit-outer-spin-button]:appearance-none'
          />
        </Field>
        {!isRequestBodySize &&
          (['required', 'non_empty'] as const).map((key) => {
            let value = 'inherit'
            if (capability[key] !== undefined) {
              value = capability[key] ? 'enabled' : 'disabled'
            }
            return (
              <Field key={key}>
                <FieldLabel htmlFor={`${props.path}-${key}`}>
                  {key === 'required'
                    ? t('Required parameter')
                    : t('Non-empty value')}
                </FieldLabel>
                <Select
                  items={presenceItems}
                  value={value}
                  onValueChange={(next) =>
                    props.onChange({
                      ...capability,
                      [key]:
                        next === 'inherit' ? undefined : next === 'enabled',
                      on_violation:
                        next === 'enabled' && !props.policyScope
                          ? 'reject'
                          : capability.on_violation,
                    })
                  }
                >
                  <SelectTrigger id={`${props.path}-${key}`} className='w-full'>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent alignItemWithTrigger={false}>
                    <SelectGroup>
                      {presenceItems.map((item) => (
                        <SelectItem key={item.value} value={item.value}>
                          {item.label}
                        </SelectItem>
                      ))}
                    </SelectGroup>
                  </SelectContent>
                </Select>
                {capability[key] && (
                  <FieldDescription>
                    {key === 'required'
                      ? t(
                          'For wildcard paths, required fields are checked within existing parent objects.'
                        )
                      : t(
                          'Rejects null, blank strings, empty objects, and empty arrays. Zero and false are valid.'
                        )}
                  </FieldDescription>
                )}
              </Field>
            )
          })}
        {!isRequestBodySize && (
          <Field>
            <FieldLabel htmlFor={`${props.path}-allowed`}>
              {t('Allowed values')}
            </FieldLabel>
            <Input
              id={`${props.path}-allowed`}
              value={capability.allowed_values?.join(', ') || ''}
              onChange={(event) =>
                props.onChange({
                  ...capability,
                  allowed_values: event.target.value
                    .split(',')
                    .map((value) => value.trim())
                    .filter(Boolean),
                })
              }
              placeholder={t('Comma separated')}
            />
          </Field>
        )}
        {(!props.policyScope || props.policyScope === 'channel') && (
          <Field>
            <FieldLabel htmlFor={`${props.path}-selection`}>
              {t('Channel selection')}
            </FieldLabel>
            <Select
              items={selectionItems}
              value={selectionValue}
              onValueChange={(value) =>
                props.onChange({
                  ...capability,
                  participate_in_selection:
                    value === 'inherit' ? undefined : value === 'enabled',
                })
              }
            >
              <SelectTrigger id={`${props.path}-selection`} className='w-full'>
                <SelectValue />
              </SelectTrigger>
              <SelectContent alignItemWithTrigger={false}>
                <SelectGroup>
                  {selectionItems.map((item) => (
                    <SelectItem key={item.value} value={item.value}>
                      {item.label}
                    </SelectItem>
                  ))}
                </SelectGroup>
              </SelectContent>
            </Select>
            {isRequestBodySize && props.userScope && (
              <FieldDescription>
                {t(
                  'Request body size limits apply only when channel selection is enabled.'
                )}
              </FieldDescription>
            )}
          </Field>
        )}
        {props.policyScope === 'channel' &&
          !isRequestBodySize &&
          !capability.media && (
            <Field>
              <FieldLabel htmlFor={`${props.path}-selection-path`}>
                {t('Selection path')}
              </FieldLabel>
              <Input
                id={`${props.path}-selection-path`}
                value={capability.selection_path ?? ''}
                placeholder={props.path}
                onChange={(event) =>
                  props.onChange({
                    ...capability,
                    selection_path: event.target.value || undefined,
                  })
                }
              />
            </Field>
          )}
        {!isRequestBodySize && !props.policyScope && (
          <Field className='col-span-2'>
            <FieldLabel htmlFor={`${props.path}-transform`}>
              {t('Input conversion')}
            </FieldLabel>
            <Select
              items={transformItems}
              value={capability.transform ?? 'inherit'}
              onValueChange={(value) =>
                props.onChange({
                  ...capability,
                  transform:
                    value === 'inherit'
                      ? undefined
                      : (value as ParameterCapability['transform']),
                  accepted_formats: undefined,
                })
              }
            >
              <SelectTrigger id={`${props.path}-transform`} className='w-full'>
                <SelectValue />
              </SelectTrigger>
              <SelectContent alignItemWithTrigger={false}>
                <SelectGroup>
                  {transformItems.map((item) => (
                    <SelectItem
                      key={item.value}
                      value={item.value}
                      disabled={
                        isBillingSensitiveParameter(
                          props.path,
                          props.userScope
                        ) &&
                        item.value !== 'inherit' &&
                        item.value !== 'none'
                      }
                    >
                      {item.label}
                    </SelectItem>
                  ))}
                </SelectGroup>
              </SelectContent>
            </Select>
            {capability.transform === 'audio_url_to_base64' && (
              <FieldDescription>
                {t(
                  'Downloads HTTP(S) media locally before validation. Requires body pass-through off. URL fields use data URLs; input_audio uses MP3/WAV Base64.'
                )}
              </FieldDescription>
            )}
          </Field>
        )}
      </FieldGroup>
    </div>
  )
}

export function CapabilitySummary(props: {
  capability: ParameterCapability
  constraintsOnly?: boolean
}) {
  const { t } = useTranslation()
  if (props.capability.media) {
    return <Badge variant='outline'>{t('Video delivery')}</Badge>
  }
  if (props.capability.transform && props.capability.transform !== 'none') {
    return (
      <Badge variant='outline'>
        {inputConversionLabel(props.capability.transform, t)}
        {Boolean(props.capability.accepted_formats?.length) &&
          ` · ${t('Keep {{formats}}', { formats: imageFormatLabels(props.capability.accepted_formats ?? []) })}`}
      </Badge>
    )
  }
  if (!props.constraintsOnly && props.capability.supported === false) {
    return <Badge variant='outline'>{t('Unsupported')}</Badge>
  }
  if (props.capability.required || props.capability.non_empty) {
    return (
      <Badge variant='outline'>
        {props.capability.required
          ? t('Required parameter')
          : t('Non-empty value')}
      </Badge>
    )
  }
  if (
    props.capability.min !== undefined ||
    props.capability.max !== undefined
  ) {
    return (
      <Badge variant='outline'>
        {props.capability.min ?? '−∞'} – {props.capability.max ?? '+∞'}
      </Badge>
    )
  }
  if (props.capability.allowed_values?.length) {
    return (
      <Badge variant='outline'>
        {t('{{count}} allowed value(s)', {
          count: props.capability.allowed_values.length,
        })}
      </Badge>
    )
  }
  return props.constraintsOnly ? (
    '—'
  ) : (
    <Badge variant='outline'>{t('Configured')}</Badge>
  )
}

export function CapabilityValidationPanel(props: {
  preview?: { passThrough: boolean }
  config: ParameterCapabilityConfig
  models: string[]
}) {
  const { t } = useTranslation()
  const [model, setModel] = useState(props.models[0] || '')
  const [selection, setSelection] = useState(false)
  const stages = [
    { value: 'selection', label: t('Channel selection') },
    { value: 'final', label: t('Final validation') },
  ]
  const [requestText, setRequestText] = useState(
    '{\n  "temperature": 1.5,\n  "max_tokens": 4096\n}'
  )
  const [parseError, setParseError] = useState('')
  const [request, setRequest] = useState<Record<string, unknown>>({
    temperature: 1.5,
    max_tokens: 4096,
  })
  const [requestBodySize, setRequestBodySize] = useState(
    new TextEncoder().encode(requestText).byteLength
  )

  let stage: 'selection' | 'final' | 'passthrough' | undefined
  if (props.preview) {
    stage = props.preview.passThrough ? 'passthrough' : 'final'
    if (selection) stage = 'selection'
  }
  const evaluation = evaluateParameterCapabilities(
    props.config,
    model,
    request,
    requestBodySize,
    stage
  )
  let evaluationLabel = t('Compatible')
  if (!evaluation.compatible) evaluationLabel = t('Rejected')
  else if (
    evaluation.evaluations.some(
      (item) => item.reason === 'image_conversion_required'
    )
  ) {
    evaluationLabel = t('Pending')
  } else if (evaluation.evaluations.some((item) => item.status === 'pending')) {
    evaluationLabel = t('Download required')
  }

  function runValidation(): void {
    try {
      const parsed: unknown = JSON.parse(requestText)
      if (
        typeof parsed !== 'object' ||
        parsed === null ||
        Array.isArray(parsed)
      ) {
        setParseError(t('Request must be a JSON object.'))
        return
      }
      setRequest(parsed as Record<string, unknown>)
      setRequestBodySize(new TextEncoder().encode(requestText).byteLength)
      setParseError('')
    } catch {
      setParseError(t('Request JSON is invalid.'))
    }
  }

  return (
    <div className='grid h-full min-h-0 grid-rows-2 md:grid-cols-2 md:grid-rows-1'>
      <div className='flex min-h-0 flex-col gap-4 overflow-auto border-r p-5'>
        <div>
          <h3 className='font-medium'>{t('Test a request')}</h3>
          <p className='text-muted-foreground text-sm'>
            {props.preview
              ? t(
                  'Use the original request for selection and the rewritten request for final validation. This preview checks the JSON you enter.'
                )
              : t(
                  'Preview whether a request is accepted and how drop or clamp policies transform it.'
                )}
          </p>
        </div>
        <FieldGroup>
          {props.preview ? (
            <Field>
              <FieldLabel htmlFor='capability-test-stage'>
                {t('Validation stage')}
              </FieldLabel>
              <Select
                items={stages}
                value={selection ? 'selection' : 'final'}
                onValueChange={(value) => setSelection(value === 'selection')}
              >
                <SelectTrigger id='capability-test-stage' className='w-full'>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent alignItemWithTrigger={false}>
                  {stages.map((item) => (
                    <SelectItem key={item.value} value={item.value}>
                      {item.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              {stage === 'passthrough' && (
                <FieldDescription>
                  {t(
                    'Pass-through requests cannot be modified. Invalid values are rejected.'
                  )}
                </FieldDescription>
              )}
            </Field>
          ) : (
            <Field>
              <FieldLabel htmlFor='capability-test-model'>
                {t('Upstream model')}
              </FieldLabel>
              {props.models.length > 0 ? (
                <Combobox
                  id='capability-test-model'
                  options={props.models.map((item) => ({
                    value: item,
                    label: item,
                  }))}
                  value={model}
                  onValueChange={(value) => setModel(value || '')}
                  allowCustomValue
                  openOnFocus
                  showAllOptionsOnFocus
                  placeholder={t('Model name')}
                  className='w-full'
                />
              ) : (
                <Input
                  id='capability-test-model'
                  value={model}
                  onChange={(event) => setModel(event.target.value)}
                  placeholder={t('Model name')}
                />
              )}
            </Field>
          )}
          <Field data-invalid={Boolean(parseError)}>
            <FieldLabel htmlFor='capability-test-request'>
              {t('Request parameters')}
            </FieldLabel>
            <Textarea
              id='capability-test-request'
              value={requestText}
              onChange={(event) => setRequestText(event.target.value)}
              rows={14}
              className='font-mono'
              aria-invalid={Boolean(parseError)}
            />
            <FieldDescription>
              {parseError ||
                t('Enter the parameter portion of a JSON request.')}
            </FieldDescription>
          </Field>
        </FieldGroup>
        <Button type='button' onClick={runValidation}>
          <FlaskConical data-icon='inline-start' />
          {t('Validate request')}
        </Button>
      </div>

      <ScrollArea className='min-h-0 p-5'>
        <div className='flex flex-col gap-4'>
          <div className='flex items-center gap-3'>
            <Badge
              variant={evaluation.compatible ? 'secondary' : 'destructive'}
            >
              {evaluationLabel}
            </Badge>
            <span className='text-muted-foreground text-sm'>
              {t('{{count}} evaluated parameter(s)', {
                count: evaluation.evaluations.length,
              })}
            </span>
          </div>

          {evaluation.evaluations.length === 0 ? (
            <Alert>
              <CircleAlert />
              <AlertTitle>{t('No configured parameters found')}</AlertTitle>
              <AlertDescription>
                {t(
                  'The request does not contain parameters constrained by the selected model.'
                )}
              </AlertDescription>
            </Alert>
          ) : (
            <div className='flex flex-col gap-2'>
              {evaluation.evaluations.map((item) => (
                <div
                  key={item.parameter}
                  className='flex items-start gap-3 rounded-lg border p-3'
                >
                  <Badge
                    variant={
                      item.status === 'rejected' ? 'destructive' : 'outline'
                    }
                  >
                    <CapabilityStatusLabel evaluation={item} />
                  </Badge>
                  <div className='min-w-0 flex-1'>
                    <div className='font-mono text-sm'>{item.parameter}</div>
                    <div className='text-muted-foreground text-xs'>
                      <CapabilityEvaluationMessage evaluation={item} />
                    </div>
                    {item.to !== undefined && (
                      <div className='mt-1 text-xs'>
                        {String(item.from)} → {String(item.to)}
                      </div>
                    )}
                  </div>
                </div>
              ))}
            </div>
          )}

          <Field>
            <FieldTitle>{t('Transformed request')}</FieldTitle>
            <Textarea
              readOnly
              value={JSON.stringify(evaluation.request, null, 2)}
              rows={12}
              className={cn(
                'font-mono',
                !evaluation.compatible && 'opacity-70'
              )}
            />
          </Field>
        </div>
      </ScrollArea>
    </div>
  )
}

function CapabilityStatusLabel(props: { evaluation: CapabilityEvaluation }) {
  const { t } = useTranslation()
  switch (props.evaluation.status) {
    case 'pending':
      return props.evaluation.reason === 'image_conversion_required'
        ? t('Pending')
        : t('Download required')
    case 'compatible':
      return t('Compatible')
    case 'rejected':
      return t('Rejected')
    case 'dropped':
      return t('Dropped')
    case 'clamped':
      return t('Clamped')
  }
}

function CapabilityEvaluationMessage(props: {
  evaluation: CapabilityEvaluation
}) {
  const { t } = useTranslation()
  switch (props.evaluation.reason) {
    case 'image_conversion_required':
      return t(
        'Images are converted on the server. The preview keeps the original input.'
      )
    case 'media_download_required':
      return t(
        'Media downloads run on the server; this preview does not fetch URLs.'
      )
    case 'media_validation_required':
      return t(
        'Video format and size are validated on the server. This preview does not fetch or upload media.'
      )
    case 'compatible':
      return t('Compatible')
    case 'unsupported':
      return t('Parameter is not supported')
    case 'required':
      return t('Parameter is required')
    case 'non_empty':
      return t('Value must not be empty')
    case 'number_required':
      return t('Value must be a number')
    case 'minimum':
      return t('Value must be at least {{value}}', {
        value: props.evaluation.constraint,
      })
    case 'maximum':
      return t('Value must be at most {{value}}', {
        value: props.evaluation.constraint,
      })
    case 'allowed_values':
      return t('Value must be one of: {{values}}', {
        values: props.evaluation.constraint,
      })
  }
}

function CapabilityConfigErrorMessage(props: {
  error: ParameterCapabilityConfigError
}) {
  const { t } = useTranslation()
  switch (props.error.code) {
    case 'invalid_policy_scope':
      return t(
        'The rule for {{path}} contains fields unavailable in this policy scope.',
        { path: props.error.path }
      )
    case 'selector_required':
      return t('{{scope}}: model selector is required', {
        scope: props.error.scope,
      })
    case 'invalid_path':
      return t('{{scope}}: invalid parameter path {{path}}', {
        scope: props.error.scope,
        path: props.error.path,
      })
    case 'inverted_range':
      return t('{{scope}}: {{path}} minimum cannot exceed maximum', {
        scope: props.error.scope,
        path: props.error.path,
      })
    case 'clamp_without_boundary':
      return t('{{scope}}: {{path}} cannot clamp without a numeric boundary', {
        scope: props.error.scope,
        path: props.error.path,
      })
    case 'invalid_media_constraints':
      return t(
        'Media conversion cannot use numeric, allowed-value, or billing constraints.'
      )
    case 'invalid_accepted_formats':
      return t(
        'Choose an image conversion and list each accepted image format only once.'
      )
    case 'invalid_presence_constraints':
      return t('Presence checks require Reject on violation.')
    case 'invalid_request_body_size':
      return t(
        '{{scope}}: request body size only supports non-negative integer byte bounds, rejection, and channel selection',
        { scope: props.error.scope }
      )
    case 'unsupported_required':
      return t('A required parameter cannot be unsupported.')
    case 'unsafe_billing_action':
      return t(
        '{{scope}}: {{path}} affects billing and must reject incompatible values',
        {
          scope: props.error.scope,
          path: props.error.path,
        }
      )
  }
}
