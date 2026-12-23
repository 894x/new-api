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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { lazy, Suspense, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ChevronDown, Loader2, RotateCcw } from '@/components/icons'
import { LoadingState } from '@/components/loading-state'
import { RateLimitUsage } from '@/components/rate-limit-usage'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import {
  ADMIN_PERMISSION_ACTIONS,
  ADMIN_PERMISSION_RESOURCES,
  hasPermission,
} from '@/lib/admin-permissions'
import { useAuthStore } from '@/stores/auth-store'

import {
  getChannelModelRoutingOverrides,
  getModelChannelRoutingOverrides,
  patchChannelModelRoutingOverrides,
  patchModelChannelRoutingOverrides,
} from '../api'
import { channelsQueryKeys } from '../lib/channel-actions'
import { getChannelTypeLabel } from '../lib/channel-utils'
import {
  collectChangedModelRoutingOverrides,
  createModelRoutingOverrideDraftState,
  getModelRoutingOverrideKey,
  MAX_MODEL_ROUTING_WEIGHT,
  mergeModelRoutingOverrideDraftState,
  parseRoutingOverrideInput,
  resetModelRoutingOverrideDraft,
  updateModelRoutingOverrideDraftField,
  type ModelRoutingOverrideDraft,
} from '../lib/model-routing-overrides'
import type {
  ModelRoutingOverride,
  ModelRoutingOverridePatch,
  ModelRoutingOverridesResponse,
} from '../types'
import { ChannelStatusFilter } from './channel-status-filter'
import { UpstreamCostFields } from './upstream-cost-fields'

const ChannelCostTiers = lazy(() =>
  import('./channel-cost-tiers').then((module) => ({
    default: module.ChannelCostTiers,
  }))
)

type ModelRoutingOverridesEditorProps = {
  active?: boolean
  showAllInitially?: boolean
  onDirtyChange?: (dirty: boolean) => void
  channelId?: number
  model?: string
  disabled?: boolean
  disabledReason?: string
}

const EMPTY_MODEL_ROUTING_OVERRIDES: ModelRoutingOverride[] = []

type ModelRoutingOverrideRowProps = {
  expanded: boolean
  editingCost: boolean
  onExpand: (open: boolean) => void
  onEditCost: () => void
  row: ModelRoutingOverride
  draft: ModelRoutingOverrideDraft
  showChannel: boolean
  disabled: boolean
  priorityInvalid: boolean
  weightInvalid: boolean
  rpmInvalid: boolean
  tpmInvalid: boolean
  costDiscountInvalid: boolean
  onChange: (field: keyof ModelRoutingOverrideDraft, value: string) => void
  onReset: () => void
}

function ModelRoutingOverrideRow(props: ModelRoutingOverrideRowProps) {
  const { t } = useTranslation()
  const rowLabel = props.showChannel ? props.row.channel_name : props.row.model
  const draftPriority = parseRoutingOverrideInput(props.draft.priority_override)
  const draftWeight = parseRoutingOverrideInput(props.draft.weight_override)
  const effectivePriority =
    draftPriority === undefined
      ? props.row.effective_priority
      : (draftPriority ?? props.row.default_priority)
  const effectiveWeight =
    draftWeight === undefined ||
    (draftWeight ?? 0) < 0 ||
    (draftWeight ?? 0) > MAX_MODEL_ROUTING_WEIGHT
      ? props.row.effective_weight
      : (draftWeight ?? props.row.default_weight)

  return (
    <Collapsible
      render={<TableBody />}
      open={props.expanded}
      onOpenChange={props.onExpand}
    >
      <TableRow className='[&>td]:align-top'>
        <TableCell className='min-w-32 whitespace-normal max-sm:px-2 sm:min-w-40'>
          <div className='flex flex-col gap-1'>
            <span className='flex min-h-8 items-center font-medium break-all'>
              {rowLabel}
            </span>
            {props.showChannel && (
              <div className='text-muted-foreground flex flex-wrap items-center gap-x-2 gap-y-1 text-xs'>
                <Badge
                  variant={
                    props.row.channel_status === 1 ? 'secondary' : 'outline'
                  }
                >
                  {props.row.channel_status === 1
                    ? t('Enabled')
                    : t('Disabled')}
                </Badge>
                <span>
                  #{props.row.channel_id} ·{' '}
                  {t(getChannelTypeLabel(props.row.channel_type))}
                </span>
              </div>
            )}
          </div>
        </TableCell>
        <TableCell className='min-w-54 max-sm:px-1.5 sm:min-w-68'>
          <UpstreamCostFields
            row={props.row}
            rowLabel={rowLabel}
            unit={props.draft.cost_unit_override ?? ''}
            value={props.draft.cost_discount_override ?? ''}
            invalid={props.costDiscountInvalid}
            disabled={props.disabled || props.expanded}
            onChange={(value) =>
              props.onChange('cost_discount_override', value)
            }
            onUnitChange={(unit, value = '') => {
              props.onChange('cost_unit_override', unit)
              props.onChange('cost_discount_override', value)
            }}
          />
          <CollapsibleTrigger
            disabled={props.disabled || props.editingCost}
            aria-label={`${t('Conditional pricing')} · ${rowLabel}`}
            render={
              <Button
                type='button'
                size='sm'
                variant='ghost'
                className='text-primary mt-1 h-auto max-w-full gap-1 px-0 py-1'
              />
            }
          >
            <ChevronDown
              aria-hidden
              className={props.expanded ? 'size-3.5' : 'size-3.5 -rotate-90'}
            />
            {t('Conditional pricing')}
          </CollapsibleTrigger>
        </TableCell>
        <TableCell className='min-w-36'>
          <Input
            type='number'
            step={1}
            value={props.draft.priority_override}
            placeholder={`${t('Inherit')} (${props.row.default_priority})`}
            aria-label={`${t('Priority')} · ${rowLabel}`}
            aria-invalid={props.priorityInvalid}
            disabled={props.disabled}
            onChange={(event) =>
              props.onChange('priority_override', event.target.value)
            }
          />
          <div className='text-muted-foreground mt-1 text-xs'>
            {t('Effective')}: {effectivePriority}
          </div>
        </TableCell>
        <TableCell className='min-w-36'>
          <Input
            type='number'
            min={0}
            max={MAX_MODEL_ROUTING_WEIGHT}
            step={1}
            value={props.draft.weight_override}
            placeholder={`${t('Inherit')} (${props.row.default_weight})`}
            aria-label={`${t('Weight')} · ${rowLabel}`}
            aria-invalid={props.weightInvalid}
            disabled={props.disabled}
            onChange={(event) =>
              props.onChange('weight_override', event.target.value)
            }
          />
          <div className='text-muted-foreground mt-1 text-xs'>
            {t('Effective')}: {effectiveWeight}
          </div>
        </TableCell>
        {(['rpm', 'tpm'] as const).map((kind) => {
          const field = `${kind}_override` as const
          const value = parseRoutingOverrideInput(props.draft[field] ?? '')
          const invalid = kind === 'rpm' ? props.rpmInvalid : props.tpmInvalid
          const effective =
            value === undefined || invalid
              ? (props.row[`effective_${kind}`] ?? 0)
              : (value ?? props.row[`default_${kind}`] ?? 0)
          return (
            <TableCell key={kind} className='min-w-36'>
              <Input
                type='number'
                min={0}
                max={Number.MAX_SAFE_INTEGER}
                step={1}
                value={props.draft[field] ?? ''}
                placeholder={`${t('Inherit')} (${props.row[`default_${kind}`] ?? 0})`}
                aria-label={`${kind === 'rpm' ? t('RPM') : t('TPM')} · ${rowLabel}`}
                aria-invalid={invalid}
                disabled={props.disabled}
                onChange={(event) => props.onChange(field, event.target.value)}
              />
              <div className='text-muted-foreground mt-1 text-xs'>
                {t('Effective')}: {effective}
              </div>
              <RateLimitUsage
                snapshot={props.row.capacity}
                kind={kind}
                limit={props.row[`effective_${kind}`] ?? 0}
              />
              {invalid && (
                <p className='text-destructive text-xs' role='alert'>
                  {t('Use a non-negative safe integer; 0 means unlimited.')}
                </p>
              )}
            </TableCell>
          )
        })}
        <TableCell className='w-16 text-right'>
          <Button
            type='button'
            variant='ghost'
            size='icon'
            aria-label={`${t('Reset')} · ${rowLabel}`}
            title={t('Reset to channel defaults')}
            disabled={
              props.disabled ||
              props.expanded ||
              (props.draft.priority_override === '' &&
                props.draft.weight_override === '' &&
                !props.draft.rpm_override &&
                !props.draft.tpm_override &&
                !props.draft.cost_unit_override &&
                !props.draft.cost_discount_override)
            }
            onClick={props.onReset}
          >
            <RotateCcw aria-hidden='true' />
          </Button>
        </TableCell>
      </TableRow>
      <CollapsibleContent render={<TableRow />}>
        <TableCell colSpan={7} className='px-2 whitespace-normal'>
          {props.expanded && (
            <div className='bg-muted/40 sticky left-2 w-[calc(100cqw-1rem)] max-w-full rounded-lg p-3'>
              <Suspense fallback={<LoadingState />}>
                <ChannelCostTiers
                  row={props.row}
                  unit={props.draft.cost_unit_override ?? ''}
                  value={props.draft.cost_discount_override ?? ''}
                  disabled={props.disabled}
                  onEdit={props.onEditCost}
                  onCancel={() => props.onExpand(false)}
                  onApply={(unit, value) => {
                    props.onChange('cost_unit_override', unit)
                    props.onChange('cost_discount_override', value)
                    props.onExpand(false)
                  }}
                />
              </Suspense>
            </div>
          )}
        </TableCell>
      </CollapsibleContent>
    </Collapsible>
  )
}

export function ModelRoutingOverridesEditor(
  props: ModelRoutingOverridesEditorProps
) {
  const { t } = useTranslation()
  const currentUser = useAuthStore((state) => state.auth.user)
  const canWrite = hasPermission(
    currentUser,
    ADMIN_PERMISSION_RESOURCES.CHANNEL,
    ADMIN_PERMISSION_ACTIONS.WRITE
  )
  const canRead = hasPermission(
    currentUser,
    ADMIN_PERMISSION_RESOURCES.CHANNEL,
    ADMIN_PERMISSION_ACTIONS.READ
  )
  const showChannel = props.channelId === undefined
  const queryKey = showChannel
    ? channelsQueryKeys.modelRoutingOverridesByModel(props.model || '')
    : channelsQueryKeys.modelRoutingOverridesByChannel(props.channelId || 0)

  const routingQuery = useQuery({
    queryKey,
    queryFn: () => {
      if (props.channelId !== undefined) {
        return getChannelModelRoutingOverrides(props.channelId)
      }
      if (props.model) {
        return getModelChannelRoutingOverrides(props.model)
      }
      throw new Error('A channel ID or model is required')
    },
    refetchInterval: (query) =>
      query.state.data?.data?.some(
        (row) => row.effective_rpm || row.effective_tpm
      )
        ? 5000
        : false,
    enabled:
      props.active !== false &&
      canRead &&
      (props.channelId !== undefined || Boolean(props.model)),
  })

  if (!canRead) {
    return (
      <Alert>
        <AlertDescription>
          {t("You don't have necessary permission")}
        </AlertDescription>
      </Alert>
    )
  }

  if (routingQuery.isLoading) {
    return (
      <div className='space-y-3' aria-label={t('Model routing overrides')}>
        <Skeleton className='h-5 w-48' />
        <Skeleton className='h-24 w-full' />
      </div>
    )
  }

  if (routingQuery.isError && !routingQuery.data) {
    return (
      <Alert variant='destructive'>
        <AlertDescription className='flex items-center justify-between gap-3'>
          <span>{t('Failed to load model routing overrides.')}</span>
          <Button
            type='button'
            variant='outline'
            size='sm'
            onClick={() => routingQuery.refetch()}
          >
            {t('Retry')}
          </Button>
        </AlertDescription>
      </Alert>
    )
  }

  return (
    <ModelRoutingOverrideRows
      key={showChannel ? props.model : props.channelId}
      onDirtyChange={props.onDirtyChange}
      showAllInitially={!!props.showAllInitially}
      rows={routingQuery.data?.data ?? EMPTY_MODEL_ROUTING_OVERRIDES}
      usageUnavailable={routingQuery.isError}
      queryKey={queryKey}
      channelId={props.channelId}
      model={props.model}
      showChannel={showChannel}
      canWrite={canWrite}
      disabled={props.disabled === true}
      disabledReason={props.disabledReason}
    />
  )
}

type ModelRoutingOverrideRowsProps = {
  onDirtyChange?: (dirty: boolean) => void
  showAllInitially: boolean
  rows: ModelRoutingOverride[]
  usageUnavailable: boolean
  queryKey: readonly unknown[]
  channelId?: number
  model?: string
  showChannel: boolean
  canWrite: boolean
  disabled: boolean
  disabledReason?: string
}

function ModelRoutingOverrideRows(props: ModelRoutingOverrideRowsProps) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [showAllChannels, setShowAllChannels] = useState(props.showAllInitially)
  const [expandedCost, setExpandedCost] = useState<string | null>(null)
  const [editingCost, setEditingCost] = useState(false)
  const [draftState, setDraftState] = useState(() =>
    createModelRoutingOverrideDraftState(props.rows)
  )
  useEffect(() => {
    if (
      expandedCost &&
      !props.rows.some(
        (row) =>
          getModelRoutingOverrideKey(row.channel_id, row.model) === expandedCost
      )
    ) {
      setExpandedCost(null)
      setEditingCost(false)
    }
  }, [expandedCost, props.rows])
  useEffect(() => {
    setDraftState((currentState) =>
      mergeModelRoutingOverrideDraftState(props.rows, currentState)
    )
  }, [props.rows])
  const serialization = useMemo(
    () => collectChangedModelRoutingOverrides(props.rows, draftState.drafts),
    [draftState.drafts, props.rows]
  )
  const changed =
    editingCost ||
    serialization.overrides.length > 0 ||
    serialization.errors.length > 0
  const onDirtyChange = props.onDirtyChange
  useEffect(() => {
    onDirtyChange?.(changed)
  }, [changed, onDirtyChange])
  const invalidFields = useMemo(
    () =>
      new Set(
        serialization.errors.map((error) => `${error.key}:${error.field}`)
      ),
    [serialization.errors]
  )
  const visibleRows =
    props.showChannel && !showAllChannels
      ? props.rows.filter((row) => row.channel_status === 1)
      : props.rows

  const mutation = useMutation({
    mutationFn: async (
      overrides: ModelRoutingOverridePatch[]
    ): Promise<ModelRoutingOverridesResponse> => {
      const response =
        props.channelId !== undefined
          ? await patchChannelModelRoutingOverrides(props.channelId, overrides)
          : await patchModelChannelRoutingOverrides(
              props.model || '',
              overrides
            )
      if (!response.success) {
        throw new Error(
          response.message || t('Failed to update model routing overrides.')
        )
      }
      return response
    },
    onSuccess: (response) => {
      queryClient.setQueryData(props.queryKey, response)
      setDraftState(createModelRoutingOverrideDraftState(response.data || []))
      void queryClient.invalidateQueries({
        queryKey: channelsQueryKeys.modelRoutingOverrides(),
      })
      toast.success(t('Model routing overrides updated.'))
    },
    onError: (error) => {
      toast.error(
        error instanceof Error
          ? error.message
          : t('Failed to update model routing overrides.')
      )
    },
  })

  const updateDraft = (
    row: ModelRoutingOverride,
    field: keyof ModelRoutingOverrideDraft,
    value: string
  ) => {
    setDraftState((currentState) =>
      updateModelRoutingOverrideDraftField(currentState, row, field, value)
    )
  }

  const resetDraft = (row: ModelRoutingOverride) => {
    setDraftState((currentState) =>
      resetModelRoutingOverrideDraft(currentState, row)
    )
  }

  const saveOverrides = () => {
    if (serialization.errors.length > 0) {
      toast.error(t('Check the highlighted fields.'))
      return
    }
    if (serialization.overrides.length === 0) return
    mutation.mutate(serialization.overrides)
  }

  return (
    <div className='space-y-3'>
      <div className='flex flex-wrap items-start justify-between gap-3'>
        <div className='space-y-1'>
          <h3 className='text-sm font-semibold'>
            {t('Model routing overrides')}
          </h3>
          <p className='text-muted-foreground text-sm'>
            {t(
              'Live usage reflects saved limits over the last 60 seconds. Reserved tokens are replaced by actual usage on completion.'
            )}
          </p>
          <p className='text-muted-foreground text-sm'>
            {t(
              'Leave a field empty to inherit the channel default. Zero is saved as an explicit override.'
            )}
          </p>
          <p className='text-muted-foreground text-sm'>
            {t(
              'Unit prices use the site currency and replace the channel discount. Leave the discount blank to inherit it.'
            )}
          </p>
          {props.showChannel && (
            <p className='text-muted-foreground text-sm'>
              {t(
                'Upstream costs are used only for profit reporting. They do not affect routing or customer prices.'
              )}
            </p>
          )}
        </div>
        {props.showChannel && props.rows.length > 0 && (
          <fieldset disabled={editingCost}>
            <ChannelStatusFilter
              showAll={showAllChannels}
              onShowAllChange={setShowAllChannels}
            />
          </fieldset>
        )}
      </div>

      {!props.canWrite && (
        <Alert>
          <AlertDescription>
            {t('You have read-only access to routing overrides.')}
          </AlertDescription>
        </Alert>
      )}

      {props.disabled && props.disabledReason && (
        <Alert>
          <AlertDescription>{props.disabledReason}</AlertDescription>
        </Alert>
      )}

      {props.rows.length === 0 && (
        <div className='text-muted-foreground rounded-lg border border-dashed p-6 text-center text-sm'>
          {props.showChannel
            ? t('No channels support this exact model.')
            : t('This channel has no configured models.')}
        </div>
      )}

      {props.rows.length > 0 && visibleRows.length === 0 && (
        <div className='text-muted-foreground rounded-lg border border-dashed p-6 text-center text-sm'>
          {t('No enabled channels support this exact model.')}
        </div>
      )}

      {visibleRows.length > 0 && (
        <div className='@container overflow-x-auto rounded-lg border'>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className='max-sm:px-2'>
                  {props.showChannel ? t('Channel') : t('Model')}
                </TableHead>
                <TableHead className='max-sm:px-1.5'>
                  {t('Upstream cost')}
                </TableHead>
                <TableHead>{t('Priority')}</TableHead>
                <TableHead>{t('Weight')}</TableHead>
                <TableHead>{t('RPM')}</TableHead>
                <TableHead>{t('TPM')}</TableHead>
                <TableHead>
                  <span className='sr-only'>{t('Reset')}</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            {visibleRows.map((row) => {
              const key = getModelRoutingOverrideKey(row.channel_id, row.model)
              const draft = draftState.drafts[key]
              if (!draft) return null
              return (
                <ModelRoutingOverrideRow
                  key={key}
                  expanded={expandedCost === key}
                  editingCost={editingCost}
                  onExpand={(open) => {
                    setExpandedCost(open ? key : null)
                    setEditingCost(false)
                  }}
                  onEditCost={() => setEditingCost(true)}
                  row={
                    props.usageUnavailable
                      ? { ...row, capacity: undefined }
                      : row
                  }
                  draft={draft}
                  showChannel={props.showChannel}
                  disabled={
                    !props.canWrite || props.disabled || mutation.isPending
                  }
                  priorityInvalid={invalidFields.has(
                    `${key}:priority_override`
                  )}
                  weightInvalid={invalidFields.has(`${key}:weight_override`)}
                  rpmInvalid={invalidFields.has(`${key}:rpm_override`)}
                  tpmInvalid={invalidFields.has(`${key}:tpm_override`)}
                  costDiscountInvalid={invalidFields.has(
                    `${key}:cost_discount_override`
                  )}
                  onChange={(field, value) => updateDraft(row, field, value)}
                  onReset={() => resetDraft(row)}
                />
              )
            })}
          </Table>
        </div>
      )}

      {serialization.errors.length > 0 && (
        <p className='text-destructive text-sm' role='alert'>
          {t('Check the highlighted fields.')}
        </p>
      )}

      {props.rows.length > 0 && props.canWrite && !props.disabled && (
        <div className='flex justify-end'>
          <Button
            type='button'
            size='sm'
            disabled={
              mutation.isPending ||
              editingCost ||
              serialization.errors.length > 0 ||
              serialization.overrides.length === 0
            }
            onClick={saveOverrides}
          >
            {mutation.isPending && (
              <Loader2 className='animate-spin' aria-hidden='true' />
            )}
            {t('Save routing overrides')}
          </Button>
        </div>
      )}
    </div>
  )
}
