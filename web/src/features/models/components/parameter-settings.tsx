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
import { useQuery } from '@tanstack/react-query'
import { lazy, Suspense, useEffect, useState } from 'react'
import { useFormContext } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Braces, FlaskConical, Table2 } from '@/components/icons'
import { LoadingState } from '@/components/loading-state'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import { FieldGroup } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Popover,
  PopoverTrigger,
  PopoverContent,
} from '@/components/ui/popover'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { ParameterConfigurationDialog } from '@/features/channels/components/dialogs/parameter-configuration-dialog'
import {
  ParameterFieldNav,
  type ParameterField,
  type ParameterSelection,
} from '@/features/channels/components/dialogs/parameter-editor'
import { ParameterJsonField } from '@/features/channels/components/parameter-json-field'
import { ParameterOverviewContext } from '@/features/channels/components/parameter-view'
import { RequestHeaderOverrideSettings } from '@/features/channels/components/request-header-override-settings'
import { ResponseOverrideSettings } from '@/features/channels/components/response-override-settings'
import type { ChannelFormValues } from '@/features/channels/lib/channel-form'
import {
  parseParameterCapabilityConfigStrict,
  validateParameterCapabilityConfig,
} from '@/features/channels/lib/parameter-capabilities'
import { validatePolicyOverride } from '@/features/channels/lib/policy-overrides'
import { UserCapabilityPreviewDialog } from '@/features/users/components/user-capability-preview'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import {
  applyBodyPatch,
  loadParameterRelease,
  releaseBody,
  type PolicyLocation,
} from '../lib/parameter-release'
import type { BodyPolicy } from '../parameter-policy-api'

const ParameterPolicyDialog = lazy(() => import('./parameter-policy-dialog'))
const bodyFields: ParameterField[] = [
  'parameter_capabilities',
  'param_override',
]
const staticFields: ParameterField[] = [
  'header_override',
  'response_header_override',
  'response_body_override',
]
type BodyField = 'parameter_capabilities' | 'param_override'
type DraftChanges = Partial<Record<BodyField, string>>
type SettingsProps = {
  modelName?: string
  userScope?: { userId: number; group: string }
  channel?: {
    id: number | null
    models: string[]
    capabilityModels: string[]
    channelType: number
    pluginKeys?: string[]
  }
  disabled?: boolean
  readOnly?: boolean
  onDraftChange: (dirty: boolean) => void
  onReleaseView?: (view: 'body' | 'static' | 'base') => void
  invalidField?: ParameterField
}

export function ParameterSettings(props: SettingsProps) {
  const { t } = useTranslation()
  const root = useAuthStore(
    (state) => state.auth.user?.role === ROLE.SUPER_ADMIN
  )
  const form = useFormContext<Pick<ChannelFormValues, ParameterField>>()
  const [active, setActive] = useState<ParameterField>('parameter_capabilities')
  const [visual, setVisual] = useState(true)
  const [modelChoice, setModelChoice] = useState<string>()
  const [changes, setChanges] = useState<DraftChanges>({})
  const [discard, setDiscard] = useState(false)
  const [preview, setPreview] = useState(false)
  const [review, setReview] = useState<'migration' | 'simulation'>()
  const [editor, setEditor] = useState<{
    field: ParameterField
    selection?: ParameterSelection
  }>()
  const { userScope, channel, onDraftChange, onReleaseView } = props
  const isBody = bodyFields.includes(active)
  const dirty = Object.keys(changes).length > 0
  const ordinaryDirty = form.formState.isDirty
  const models = channel?.models ?? []
  const model =
    props.modelName ??
    (modelChoice !== undefined &&
    (dirty || !modelChoice || models.includes(modelChoice))
      ? modelChoice
      : (models[0] ?? ''))
  const [releaseUser, setReleaseUser] = useState(0)
  const [chooseUser, setChooseUser] = useState(false)
  const [id, setId] = useState('0')
  const validId = /^\d+$/.test(id) && Number.isSafeInteger(Number(id))
  const userId = userScope?.userId ?? releaseUser
  let location: PolicyLocation = { scope: 'model' }
  let defaultLabel = t('Model default')
  let description = t(
    'Configure defaults inherited by all channels for this public model.'
  )
  if (channel) {
    location = { scope: 'channel', channelId: String(channel.id) }
    defaultLabel = t('Channel default')
    description = t(
      'Define channel defaults and model-specific parameter constraints used before sending requests upstream.'
    )
  } else if (userScope) {
    location = { scope: 'user', userId: String(userId), group: userScope.group }
    defaultLabel = t('User override')
    description = t(
      'A user rule replaces the entire rule for that parameter. Other parameters keep their model and channel settings.'
    )
  }
  const inspectable =
    root && !props.readOnly && !!model && (!channel || !!channel.id)
  const release = useQuery({
    queryKey: ['parameter-release', model, userId],
    queryFn: () => loadParameterRelease(model, userId),
    enabled: inspectable && !dirty && !editor && !review,
    retryOnMount: false,
    gcTime: 0,
    staleTime: Infinity,
    retry: false,
    refetchOnReconnect: false,
    refetchOnWindowFocus: false,
    meta: { errorToast: false },
  })
  const data = inspectable ? release.data : undefined
  const report = data?.report
  const live = data?.live
  const target = data && releaseBody(data.draft, location)
  const current = live && releaseBody(live, location)
  const available =
    !!data &&
    data.draft.media_mode === 'support_only' &&
    data.report.risk !== 'red' &&
    Object.keys(data.draft.channels ?? {}).length > 0 &&
    (!channel || !!target) &&
    (!userScope ||
      Object.values(data.report.sources.groups ?? {}).some((groups) =>
        groups.includes(userScope.group)
      ))
  const busy = inspectable && release.isFetching
  const migrated =
    !!live &&
    live.source_digest !== data?.draft.source_digest &&
    !!report?.active
  const showDraft = available && (dirty || !visual)
  const activePolicy = showDraft ? target : current
  const errors: Partial<Record<BodyField, string>> = {}
  const patch: Partial<BodyPolicy> = {}
  const targetModel =
    channel && data
      ? (data.draft.channels?.[String(channel.id)]?.upstream_model ?? model)
      : model
  for (const name of Object.keys(changes) as BodyField[]) {
    const value = changes[name]?.trim() || '{}'
    try {
      if (name === 'parameter_capabilities') {
        const parsed = parseParameterCapabilityConfigStrict(
          value,
          location.scope
        )
        if (
          !parsed.success ||
          validateParameterCapabilityConfig(
            parsed.config,
            !!userScope,
            location.scope,
            [targetModel]
          ).length
        ) {
          errors[name] = t('Fix parameter capability errors before saving.')
        } else patch[name] = JSON.parse(value)
      } else {
        const parsed = JSON.parse(value)
        const error = validatePolicyOverride(parsed, location.scope, t)
        if (error) errors[name] = error
        else patch[name] = parsed
      }
    } catch {
      errors[name] = t('Invalid JSON')
    }
  }
  const invalid = Object.keys(errors)[0] as BodyField | undefined
  const draft =
    data &&
    (dirty && !invalid
      ? applyBodyPatch(data.draft, location, patch)
      : data.draft)
  const manageBody = available || !!live || !!releaseUser
  const blockBody =
    busy ||
    (inspectable && !data && !release.isError) ||
    (!!releaseUser && !available) ||
    (!!live && !available) ||
    (available && ordinaryDirty && !dirty)
  const disabled = props.disabled || props.readOnly
  const capabilityLabel = channel
    ? t('Channel capabilities')
    : t('Model capabilities')
  if (showDraft || live) {
    description = channel
      ? t(
          'Selection checks the normalized request. Final validation checks the outgoing request after channel overrides.'
        )
      : t(
          'Admission checks the original request before model and user overrides.'
        )
  }
  let lockedFields: ParameterField[] | undefined
  if (dirty) lockedFields = staticFields
  else if (blockBody) lockedFields = bodyFields
  const section = isBody ? 'body' : 'static'
  useEffect(() => onDraftChange(dirty), [onDraftChange, dirty])
  useEffect(
    () => onReleaseView?.(manageBody || busy ? section : 'base'),
    [onReleaseView, section, manageBody, busy]
  )
  useEffect(() => {
    if (
      props.invalidField &&
      [...bodyFields, ...staticFields].includes(props.invalidField)
    ) {
      setActive(props.invalidField)
      setVisual(false)
    }
  }, [props.invalidField])
  function inspect(field: ParameterField, selection?: ParameterSelection) {
    setEditor({ field, selection })
  }
  function editBody(name: BodyField, value: string) {
    setChanges((previous) => {
      const next = { ...previous }
      if (value === JSON.stringify(target?.[name] ?? {}, null, 2)) {
        delete next[name]
      } else next[name] = value
      return next
    })
  }
  function bodyInput(name: BodyField) {
    if (!showDraft && !live) return undefined
    return {
      value:
        changes[name] ?? JSON.stringify(activePolicy?.[name] ?? {}, null, 2),
      onChange: (value: string) => editBody(name, value),
      error: errors[name],
    }
  }
  const legacyValues = form.getValues()
  const editorValues = {
    parameter_capabilities: legacyValues.parameter_capabilities,
    param_override: legacyValues.param_override,
    header_override: legacyValues.header_override,
    response_header_override: legacyValues.response_header_override,
    response_body_override: legacyValues.response_body_override,
  }
  if (available) {
    editorValues.parameter_capabilities =
      changes.parameter_capabilities ??
      JSON.stringify(target?.parameter_capabilities ?? {}, null, 2)
    editorValues.param_override =
      changes.param_override ??
      JSON.stringify(target?.param_override ?? {}, null, 2)
  }
  function openReview(tab: 'migration' | 'simulation') {
    if (invalid) {
      setActive(invalid)
      setVisual(false)
      return
    }
    setReview(tab)
  }
  return (
    <>
      <div className='flex min-w-0 shrink-0 flex-wrap items-center gap-x-3 border-b lg:flex-nowrap'>
        <ParameterFieldNav
          active={active}
          capabilityLabel={capabilityLabel}
          onChange={setActive}
          errors={{ ...form.formState.errors, ...errors }}
        />
        <div className='flex w-full shrink-0 items-center border-t py-1.5 lg:w-auto lg:border-0'>
          <ToggleGroup
            size='sm'
            spacing={1}
            aria-label={t('Mode')}
            className='bg-muted [&_button[aria-pressed=true]]:bg-background rounded-xl p-1 [&_button[aria-pressed=true]]:shadow-sm'
            value={[visual ? 'visual' : 'json']}
            onValueChange={(values) => {
              if (values.length) setVisual(values[0] === 'visual')
            }}
          >
            <ToggleGroupItem value='visual'>
              <Table2 />
              {t('Visual')}
            </ToggleGroupItem>
            <ToggleGroupItem value='json'>
              <Braces />
              {t('JSON Editor')}
            </ToggleGroupItem>
          </ToggleGroup>
        </div>
      </div>
      {isBody &&
        root &&
        !props.readOnly &&
        (report || inspectable || (!!channel?.id && !!models.length)) && (
          <div className='flex min-w-0 flex-wrap items-center gap-2 text-xs'>
            {channel?.id && !!models.length && (
              <div className='w-56 max-w-full'>
                <Combobox
                  className='h-8'
                  aria-label={t('Model')}
                  value={model || '__defaults__'}
                  disabled={dirty || !!editor || !!review || ordinaryDirty}
                  options={[
                    ...models.map((value) => ({ label: value, value })),
                    { value: '__defaults__', label: t('Channel defaults') },
                  ]}
                  onValueChange={(value) => {
                    if (value) {
                      setModelChoice(value === '__defaults__' ? '' : value)
                    }
                  }}
                />
              </div>
            )}
            {!userScope && !channel && (
              <Popover open={chooseUser} onOpenChange={setChooseUser}>
                <PopoverTrigger
                  render={
                    <Button
                      type='button'
                      variant='outline'
                      size='sm'
                      disabled={dirty || ordinaryDirty || busy}
                    />
                  }
                >
                  {userId ? `${t('User')} #${userId}` : t('All users')}
                </PopoverTrigger>
                <PopoverContent className='w-80 space-y-2'>
                  <label htmlFor='migration-user' className='text-sm'>
                    {t('Release scope by user ID (0 for all users)')}
                  </label>
                  <Input
                    id='migration-user'
                    type='number'
                    min={0}
                    step={1}
                    value={id}
                    onChange={(event) => setId(event.target.value)}
                    aria-invalid={!validId}
                  />
                  <Button
                    type='button'
                    disabled={!validId}
                    size='sm'
                    onClick={() => {
                      setReleaseUser(Number(id))
                      setChooseUser(false)
                    }}
                  >
                    {t('Apply')}
                  </Button>
                </PopoverContent>
              </Popover>
            )}
            {busy && <LoadingState />}
            {!busy && report && (
              <>
                <span className='text-muted-foreground'>
                  {t('Current version')}
                </span>
                <Badge variant='outline' title={live?.revision}>
                  {live ? 'V2' : 'V1'}
                </Badge>
                {showDraft && (
                  <Badge variant='secondary'>{t('V2 draft')}</Badge>
                )}
                {userScope && (
                  <span className='text-muted-foreground'>
                    {t('User')} #{userId} · {userScope.group}
                  </span>
                )}
                {!available && (
                  <span className='text-muted-foreground'>
                    {t('Publication blocked')}
                  </span>
                )}
              </>
            )}
            {!busy && !report && inspectable && release.isError && (
              <>
                <span className='text-muted-foreground'>
                  {t('Could not load the release. Showing base settings.')}
                </span>
                <Button
                  variant='outline'
                  type='button'
                  size='sm'
                  onClick={() => void release.refetch()}
                  disabled={ordinaryDirty}
                >
                  {t('Retry')}
                </Button>
              </>
            )}
            {available && ordinaryDirty && !dirty && (
              <span>
                {t(
                  'Save or discard the current changes before switching sections.'
                )}
              </span>
            )}
          </div>
        )}
      {isBody && migrated && (
        <Alert>
          <AlertDescription>
            {t(
              'V1 settings changed. Review the regenerated draft against the active revision before publishing.'
            )}
          </AlertDescription>
        </Alert>
      )}
      <ParameterOverviewContext.Provider
        value={{ active, inspect: visual ? inspect : undefined }}
      >
        <FieldGroup className='gap-3'>
          <ParameterJsonField
            name='parameter_capabilities'
            label={capabilityLabel}
            defaultLabel={defaultLabel}
            policyScope={showDraft || live ? location.scope : undefined}
            draft={bodyInput('parameter_capabilities')}
            description={description}
            disabled={disabled || blockBody}
            onEdit={() => inspect('parameter_capabilities')}
            template={{
              defaults: {
                temperature: {
                  min: 0,
                  max: 2,
                  ...(!available && { on_violation: 'reject' }),
                },
              },
              rules: [],
            }}
            extraActions={
              userScope &&
              !dirty && (
                <Button
                  type='button'
                  variant='outline'
                  size='sm'
                  disabled={props.disabled}
                  onClick={async () => {
                    if (await form.trigger('parameter_capabilities')) {
                      setPreview(true)
                    }
                  }}
                >
                  {t('Preview effective capabilities')}
                </Button>
              )
            }
          />
          <ParameterJsonField
            name='param_override'
            label={t('Request Body Override')}
            description={t(
              'Override request parameters. Cannot override stream parameter.'
            )}
            policyScope={showDraft || live ? location.scope : undefined}
            draft={bodyInput('param_override')}
            template={{
              operations: [
                {
                  mode: 'set',
                  path: 'temperature',
                  value: 0.7,
                  ...(channel
                    ? {
                        conditions: [
                          { path: 'model', mode: 'prefix', value: 'gpt' },
                        ],
                        logic: 'AND',
                      }
                    : { keep_origin: true }),
                },
              ],
            }}
            disabled={disabled || blockBody}
            onEdit={() => inspect('param_override')}
          />
          <RequestHeaderOverrideSettings
            onEdit={() => inspect('header_override')}
            disabled={disabled || dirty}
          />
          <ResponseOverrideSettings
            onEdit={inspect}
            disabled={disabled || dirty}
          />
        </FieldGroup>
      </ParameterOverviewContext.Provider>
      {dirty && !isBody && (
        <p role='status' className='text-muted-foreground text-xs'>
          {t('Save or discard the current changes before switching sections.')}
        </p>
      )}
      {(isBody || dirty) &&
        report &&
        (available || live || report.risk === 'red') &&
        !busy && (
          <div className='flex flex-wrap items-center justify-end gap-2'>
            {dirty && (
              <Button
                type='button'
                variant='ghost'
                onClick={() => setDiscard(true)}
              >
                {t('Discard changes')}
              </Button>
            )}
            {available && (
              <Button
                type='button'
                variant='outline'
                disabled={disabled || (ordinaryDirty && !dirty)}
                onClick={() => openReview('simulation')}
              >
                <FlaskConical />
                {t('Request simulation')}
              </Button>
            )}
            <Button
              type='button'
              disabled={disabled || (ordinaryDirty && !dirty)}
              onClick={() => openReview('migration')}
            >
              {available ? t('Review and publish') : t('Migration report')}
            </Button>
          </div>
        )}
      {discard && (
        <ConfirmDialog
          open
          onOpenChange={setDiscard}
          title={t('Discard unsaved changes?')}
          desc={t('Your changes have not been saved.')}
          confirmText={t('Discard changes')}
          handleConfirm={() => {
            setChanges({})
            setDiscard(false)
            setVisual(true)
          }}
        />
      )}
      {preview && userScope && (
        <UserCapabilityPreviewDialog
          userId={userId}
          group={userScope.group}
          model={model}
          capabilities={JSON.parse(
            form.getValues('parameter_capabilities')?.trim() || '{}'
          )}
          onClose={() => setPreview(false)}
        />
      )}
      {review && report && draft && inspectable && (
        <Suspense fallback={<LoadingState />}>
          <ParameterPolicyDialog
            model={model}
            userId={userId}
            group={userScope?.group}
            review={{
              report,
              location,
              inherited: !!live && !report.active,
              draft,
              tab: review,
              onPublished: () => {
                setChanges({})
                setVisual(true)
                void release.refetch()
              },
            }}
            onClose={() => setReview(undefined)}
          />
        </Suspense>
      )}
      {editor && !disabled && (
        <ParameterConfigurationDialog
          initial={editor.field}
          initialSelection={editor.selection}
          values={editorValues}
          policyScope={available ? location.scope : undefined}
          modelScope={!channel}
          userScope={!!userScope}
          models={
            available ? [targetModel] : (channel?.capabilityModels ?? [model])
          }
          channelType={channel?.channelType}
          pluginKeys={channel?.pluginKeys}
          lockedFields={lockedFields}
          onClose={() => setEditor(undefined)}
          onApply={(field, value) => {
            if (
              available &&
              (field === 'parameter_capabilities' || field === 'param_override')
            ) {
              editBody(field, value)
              return
            }
            form.setValue(
              field,
              !channel && bodyFields.includes(field) && !value ? '{}' : value,
              { shouldDirty: true, shouldValidate: true }
            )
          }}
        />
      )}
    </>
  )
}
