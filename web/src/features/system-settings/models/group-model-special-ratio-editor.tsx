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
import { skipToken, useQuery } from '@tanstack/react-query'
import { useEffect, useId, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { EmptyState } from '@/components/empty-state'
import { ChevronDown, Pencil, Plus, Trash2 } from '@/components/icons'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { Combobox } from '@/components/ui/combobox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { getEnabledModels } from '@/features/channels/api'
import { formatPricingAmount } from '@/features/model-pricing/currency'
import type { CustomerModelPrice } from '@/features/pricing/types'
import { getCustomerPriceSchema } from '@/features/users/api'
import { toIntlLocale } from '@/i18n/languages'
import {
  ADMIN_PERMISSION_ACTIONS,
  ADMIN_PERMISSION_RESOURCES,
  hasPermission,
} from '@/lib/admin-permissions'
import { getBillingCurrencyDisplay } from '@/lib/currency'
import { requireServerSuccess } from '@/lib/server-error-message'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'
import { useSystemConfigStore } from '@/stores/system-config-store'

import {
  CustomerPriceFields,
  type CustomerPriceDraft,
} from './customer-price-fields'
import {
  billingGroupModelRatiosSchema,
  groupModelSpecialRatiosSchema,
  type BillingGroupModelRatios,
} from './lib/group-model-special-ratios'

type Rule = { group: string; model: string; ratio: string }
type ModelRule = {
  group: string
  model: string
  ratio?: number
  fixed?: CustomerModelPrice
}
type Props = {
  value: BillingGroupModelRatios
  onChange: (value: BillingGroupModelRatios) => void
  disabled?: boolean
} & (
  | {
      fixedGroup: string
      groupOptions?: never
      customer?: {
        userId: number
        onEditingChange: (editing: boolean) => void
        prices: Record<string, CustomerModelPrice>
        onChange: (prices: Record<string, CustomerModelPrice>) => void
      }
    }
  | { fixedGroup?: never; groupOptions: string[]; customer?: never }
)

function removeModelRatio(
  value: BillingGroupModelRatios,
  group: string,
  model: string
): BillingGroupModelRatios {
  const next = { ...value, [group]: { ...value[group] } }
  delete next[group][model]
  if (Object.keys(next[group]).length === 0) delete next[group]
  return next
}

export function GroupModelSpecialRatioEditor(props: Props) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const formID = useId()
  const scoped = props.fixedGroup !== undefined
  const site = useSystemConfigStore((state) => state.config.currency)
  const display = getBillingCurrencyDisplay(site)
  const currency = {
    label: display.kind === 'currency' ? display.currencyCode : display.symbol,
    symbol: display.symbol,
    exchangeRate: display.exchangeRate,
  }
  const [priceDraft, setPriceDraft] = useState<CustomerPriceDraft>({
    unit: 'ratio',
    price: '',
    tiers: [],
  })
  const fixed = priceDraft.unit !== 'ratio'
  const addLabel = props.customer ? t('Add model price') : t('Add model ratio')
  const editLabel = props.customer
    ? t('Edit model pricing')
    : t('Edit model ratio')
  const canReadChannels = useAuthStore((state) =>
    hasPermission(
      state.auth.user,
      ADMIN_PERMISSION_RESOURCES.CHANNEL,
      ADMIN_PERMISSION_ACTIONS.READ
    )
  )
  const [draft, setDraft] = useState<Rule | null>(null)
  const inlineRef = useRef<HTMLFieldSetElement>(null)
  const editingInline = !!props.customer && draft !== null
  useEffect(() => {
    if (editingInline) inlineRef.current?.scrollIntoView?.({ block: 'nearest' })
  }, [editingInline])
  const [original, setOriginal] = useState<{
    group: string
    model: string
  } | null>(null)
  const modelsQuery = useQuery({
    queryKey: ['enabled-models'],
    queryFn: async () => requireServerSuccess(await getEnabledModels()),
    enabled: draft !== null && canReadChannels,
    staleTime: 60_000,
  })
  const userId = props.customer?.userId
  const selectedModel = draft?.model
  const priceSchema = useQuery({
    queryKey: ['customer-price-schema', userId, selectedModel],
    queryFn:
      userId && selectedModel && fixed
        ? () => getCustomerPriceSchema(userId, selectedModel)
        : skipToken,
    staleTime: 60_000,
    retry: false,
  })
  const rows: ModelRule[] = Object.entries(props.value).flatMap(
    ([group, models]) =>
      Object.entries(models).map(([model, ratio]) => ({ group, model, ratio }))
  )
  if (props.customer) {
    for (const [model, price] of Object.entries(props.customer.prices)) {
      rows.push({ group: props.fixedGroup, model, fixed: price })
    }
  }
  const ratio = Number(draft?.ratio)
  const invalidRatio =
    !draft?.ratio.trim() || !Number.isFinite(ratio) || ratio < 0
  let error = ''
  if (draft) {
    if (
      fixed
        ? !priceDraft.price.trim() && priceDraft.tiers.length === 0
        : !draft.ratio.trim()
    ) {
      error = t('Value is required')
    } else if (
      fixed
        ? !Number.isFinite(Number(priceDraft.price)) ||
          Number(priceDraft.price) < 0
        : invalidRatio
    ) {
      error = t('Must be ≥ 0')
    } else if (!draft.group.trim() || !draft.model.trim()) {
      error = t('Value is required')
    } else if (
      !billingGroupModelRatiosSchema.safeParse({
        [draft.group]: { [draft.model]: fixed ? 1 : ratio },
      }).success
    ) {
      error = t('Invalid model special ratios')
    } else if (
      (Object.hasOwn(props.value[draft.group] ?? {}, draft.model) ||
        Object.hasOwn(props.customer?.prices ?? {}, draft.model)) &&
      (original?.group !== draft.group || original?.model !== draft.model)
    ) {
      error = t('Values must be unique')
    }
  }

  const canApply =
    !error && !props.disabled && (!fixed || priceSchema.isSuccess)
  const edit = (row?: ModelRule) => {
    setOriginal(row ?? null)
    setPriceDraft({
      unit: row?.fixed?.unit ?? 'ratio',
      price: String(row?.fixed?.price ?? ''),
      tiers: row?.fixed?.tiers ?? [],
    })
    setDraft({
      group: row?.group ?? props.fixedGroup ?? props.groupOptions?.[0] ?? '',
      model: row?.model ?? '',
      ratio: String(row?.ratio ?? 1),
    })
    props.customer?.onEditingChange(true)
  }
  const close = () => {
    setDraft(null)
    props.customer?.onEditingChange(false)
  }
  const apply = () => {
    if (!draft || !canApply) return
    // The drawer owns the form. Check only this model's inputs on Apply.
    const invalid =
      inlineRef.current?.querySelector<HTMLInputElement>('input:invalid')
    if (invalid) {
      invalid.reportValidity()
      return
    }
    let next = props.value
    if (original) {
      next = removeModelRatio(next, original.group, original.model)
    }
    if (props.customer) {
      const prices = { ...props.customer.prices }
      if (original) delete prices[original.model]
      if (priceDraft.unit !== 'ratio') {
        prices[draft.model] = {
          unit: priceDraft.unit,
          tiers: priceDraft.tiers,
          ...(priceDraft.price.trim()
            ? { price: Number(priceDraft.price) }
            : {}),
        }
      }
      props.customer.onChange(prices)
    }
    props.onChange(
      fixed
        ? next
        : {
            ...next,
            [draft.group]: {
              ...next[draft.group],
              [draft.model]: ratio,
            },
          }
    )
    close()
  }

  const modelField = draft && (
    <div className='min-w-0 space-y-1.5'>
      <Label
        className={props.customer ? 'sr-only' : undefined}
        htmlFor={`${formID}-model`}
      >
        {t('Public model ID')}
      </Label>
      <Combobox
        id={`${formID}-model`}
        allowCustomValue
        placeholder={t('Select or enter model name')}
        options={(modelsQuery.data?.data ?? []).map((model) => ({
          value: model,
          label: model,
        }))}
        value={draft.model}
        onValueChange={(value) => {
          const model = value?.trim() ?? ''
          if (model !== draft.model) {
            setPriceDraft((current) => ({ ...current, tiers: [] }))
          }
          setDraft({ ...draft, model })
        }}
      />
    </div>
  )
  const ratioField = draft && (
    <div className='min-w-0 space-y-1.5'>
      <Label
        className={props.customer ? 'sr-only' : undefined}
        htmlFor={`${formID}-ratio`}
      >
        {t('Ratio')}
      </Label>
      <Input
        id={`${formID}-ratio`}
        type='number'
        min={0}
        step='any'
        value={draft.ratio}
        onChange={(event) => setDraft({ ...draft, ratio: event.target.value })}
        aria-invalid={invalidRatio}
      />
    </div>
  )
  const fields = draft && (
    <>
      {!scoped && (
        <div className='min-w-0 space-y-1.5'>
          <Label htmlFor={`${formID}-group`}>{t('Billing group')}</Label>
          <Combobox
            id={`${formID}-group`}
            allowCustomValue
            options={props.groupOptions.map((group) => ({
              value: group,
              label: group,
            }))}
            value={draft.group}
            onValueChange={(value) =>
              setDraft({ ...draft, group: value?.trim() ?? '' })
            }
          />
        </div>
      )}
      {props.customer ? (
        <CustomerPriceFields
          modelField={modelField}
          ratioField={ratioField}
          value={priceDraft}
          onChange={setPriceDraft}
          currency={currency}
          schema={priceSchema.data ?? {}}
        />
      ) : (
        <>
          {modelField}
          {ratioField}
        </>
      )}
      {fixed && priceSchema.isFetching && (
        <p role='status'>{t('Loading...')}</p>
      )}
      {fixed && priceSchema.isError && (
        <Button
          type='button'
          variant='outline'
          onClick={() => void priceSchema.refetch()}
        >
          {t('Retry')}
        </Button>
      )}
      {error && (invalidRatio || draft.model || !scoped) && (
        <p role='alert' className='text-destructive text-sm'>
          {error}
        </p>
      )}
    </>
  )

  const formatter = new Intl.NumberFormat(locale, { maximumFractionDigits: 20 })
  if (props.customer) {
    const inlineEditor = draft && (
      <fieldset
        ref={inlineRef}
        aria-label={original ? editLabel : addLabel}
        className='min-w-0 scroll-my-3 space-y-3 border-t p-3'
        onKeyDown={(event) => {
          if (event.defaultPrevented || event.nativeEvent.isComposing) return
          if (
            event.target instanceof HTMLInputElement &&
            event.key === 'Enter'
          ) {
            event.preventDefault()
            if (event.target.getAttribute('role') !== 'combobox') apply()
          }
        }}
      >
        {fields}
        <div className='flex justify-end gap-2'>
          <Button type='button' size='sm' variant='outline' onClick={close}>
            {t('Cancel')}
          </Button>
          <Button type='button' size='sm' disabled={!canApply} onClick={apply}>
            {t('Apply')}
          </Button>
        </div>
      </fieldset>
    )
    const units = {
      second: t('Per second'),
      request: t('Per request'),
      image: t('Per image'),
    }
    const customer = props.customer
    return (
      <div className='min-w-0 space-y-2'>
        {rows.map((row) => {
          const expanded = !!draft && original?.model === row.model
          return (
            <Collapsible
              key={row.model}
              open={expanded}
              onOpenChange={(open) => (open ? edit(row) : close())}
              className={cn(
                'min-w-0 rounded-lg border',
                expanded && 'border-primary/45 bg-background/30'
              )}
            >
              <div className='flex min-w-0 items-center gap-1 p-1'>
                <CollapsibleTrigger
                  render={
                    <Button
                      type='button'
                      variant='ghost'
                      aria-label={editLabel}
                      aria-description={row.model}
                      className='grid h-auto min-w-0 flex-1 grid-cols-[minmax(0,1fr)_auto_auto] gap-2 px-2 py-2 text-left whitespace-normal aria-disabled:opacity-60 aria-expanded:bg-transparent sm:gap-3'
                    />
                  }
                  disabled={props.disabled || (!!draft && !expanded)}
                >
                  <span className='min-w-0 break-all'>{row.model}</span>
                  <span className='text-muted-foreground text-xs tabular-nums'>
                    {row.fixed ? (
                      <>
                        {row.fixed.price == null
                          ? t('Inherit')
                          : formatPricingAmount(row.fixed.price, currency)}{' '}
                        · {units[row.fixed.unit]}
                      </>
                    ) : (
                      <>
                        {t('Ratio')} ·{' '}
                        <span>{formatter.format(row.ratio ?? 0)}</span>
                      </>
                    )}
                  </span>
                  <ChevronDown
                    aria-hidden='true'
                    className='size-4 transition-transform group-aria-expanded/button:rotate-180'
                  />
                </CollapsibleTrigger>
                <Button
                  type='button'
                  variant='ghost'
                  size='icon-sm'
                  aria-label={t('Remove')}
                  aria-description={row.model}
                  disabled={props.disabled || !!draft}
                  onClick={() => {
                    if (row.fixed) {
                      const next = { ...customer.prices }
                      delete next[row.model]
                      customer.onChange(next)
                    } else {
                      props.onChange(
                        removeModelRatio(props.value, row.group, row.model)
                      )
                    }
                  }}
                >
                  <Trash2 />
                </Button>
              </div>
              <CollapsibleContent>
                {expanded && inlineEditor}
              </CollapsibleContent>
            </Collapsible>
          )
        })}
        <Collapsible
          open={!!draft && !original}
          onOpenChange={(open) => (open ? edit() : close())}
          className={cn(
            draft &&
              !original &&
              'rounded-lg border border-primary/45 bg-background/30'
          )}
        >
          <CollapsibleTrigger
            disabled={props.disabled || (!!draft && !!original)}
            render={
              <Button
                type='button'
                variant={draft && !original ? 'ghost' : 'outline'}
                className='aria-disabled:opacity-50'
              />
            }
          >
            <Plus /> {addLabel}
          </CollapsibleTrigger>
          <CollapsibleContent>{!original && inlineEditor}</CollapsibleContent>
        </Collapsible>
      </div>
    )
  }

  const description = t(
    'Use the client-facing model ID before channel mapping. Model rules override group rules; unconfigured models keep the existing billing rules.'
  )
  return (
    <div className='min-w-0 space-y-3'>
      {!scoped && (
        <p className='text-muted-foreground text-sm'>{description}</p>
      )}
      {!scoped && rows.length === 0 && (
        <EmptyState
          className='min-h-24'
          title={t('No special ratios configured')}
        />
      )}
      {rows.map((row) => (
        <div
          key={JSON.stringify([row.group, row.model])}
          className='grid min-w-0 gap-3 rounded-lg border p-3 sm:grid-cols-[1fr_1fr_auto_auto] sm:items-center'
        >
          {!scoped && (
            <div className='min-w-0 break-all'>
              <span className='text-muted-foreground block text-xs'>
                {t('Billing group')}
              </span>
              {row.group}
            </div>
          )}
          <div className='min-w-0 break-all'>
            <span className='text-muted-foreground block text-xs'>
              {t('Public model ID')}
            </span>
            {row.model}
          </div>
          <div>
            <span className='text-muted-foreground block text-xs'>
              {t('Ratio')}
            </span>
            {formatter.format(row.ratio ?? 0)}
          </div>
          <div className='flex justify-end gap-1'>
            <Button
              type='button'
              variant='ghost'
              size='icon'
              disabled={props.disabled}
              aria-label={editLabel}
              onClick={() => edit(row)}
            >
              <Pencil />
            </Button>
            <Button
              type='button'
              variant='ghost'
              size='icon'
              disabled={props.disabled}
              aria-label={t('Remove')}
              onClick={() =>
                props.onChange(
                  removeModelRatio(props.value, row.group, row.model)
                )
              }
            >
              <Trash2 />
            </Button>
          </div>
        </div>
      ))}
      <Button
        type='button'
        variant='outline'
        disabled={props.disabled}
        onClick={() => edit()}
      >
        <Plus /> {addLabel}
      </Button>
      <Dialog
        open={draft !== null}
        onOpenChange={(open) => {
          if (!open) close()
        }}
        title={original ? editLabel : addLabel}
        description={description}
        footer={
          <>
            <Button type='button' variant='outline' onClick={close}>
              {t('Cancel')}
            </Button>
            <Button type='submit' form={formID} disabled={!canApply}>
              {t('Apply')}
            </Button>
          </>
        }
      >
        {draft && (
          <form
            id={formID}
            className='space-y-4'
            onSubmit={(event) => {
              event.preventDefault()
              event.stopPropagation()
              apply()
            }}
          >
            {fields}
          </form>
        )}
      </Dialog>
    </div>
  )
}

export function GroupModelSpecialRatioPoliciesEditor(props: {
  value: string
  groupOptions: string[]
  userGroupOptions: string[]
  onChange: (value: string) => void
}) {
  const { t } = useTranslation()
  const [userGroup, setUserGroup] = useState('')
  const selectorID = useId()
  let parsed: unknown
  try {
    parsed = JSON.parse(props.value || '{}')
  } catch {
    parsed = null
  }
  const result = groupModelSpecialRatiosSchema.safeParse(parsed)
  if (!result.success) {
    return (
      <p role='alert' className='text-destructive'>
        {t('Invalid model special ratios')}
      </p>
    )
  }
  const names = [
    ...new Set([...props.userGroupOptions, ...Object.keys(result.data)]),
  ].sort()
  const selected = userGroup || names[0] || ''
  return (
    <div className='space-y-4 rounded-lg border p-4'>
      <h3 className='font-medium'>{t('Model special ratio rules')}</h3>
      <div className='space-y-2'>
        <Label htmlFor={selectorID}>{t('User group')}</Label>
        <Combobox
          id={selectorID}
          allowCustomValue
          options={names.map((name) => ({ value: name, label: name }))}
          value={selected}
          onValueChange={(value) => setUserGroup(value?.trim() ?? '')}
        />
      </div>
      {selected && (
        <GroupModelSpecialRatioEditor
          value={result.data[selected] ?? {}}
          groupOptions={props.groupOptions}
          onChange={(value) => {
            const next = { ...result.data, [selected]: value }
            if (Object.keys(value).length === 0) delete next[selected]
            props.onChange(JSON.stringify(next, null, 2))
          }}
        />
      )}
    </div>
  )
}
