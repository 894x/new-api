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
import { zodResolver } from '@hookform/resolvers/zod'
import { nanoid } from 'nanoid'
import { useState, type ComponentProps } from 'react'
import { Controller, useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { ArrowRight, Check, CreditCard, Info } from '@/components/icons'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  InputGroup,
  InputGroupInput,
  InputGroupAddon,
} from '@/components/ui/input-group'
import { Switch } from '@/components/ui/switch'
import { convertBillingCurrencyToUSD } from '@/lib/currency'
import { useSystemConfigStore } from '@/stores/system-config-store'

import { useKeyCurrency } from '../../hooks/use-key-currency'
import type { KeyStatus, MultiKeyChange, MultiKeyUpdate } from '../../types'

interface KeyFormProps {
  keys: KeyStatus[]
  batch: boolean
  confirm: (change: MultiKeyChange) => void
}

// The API accepts decimal strings in billionths of a dollar, never exponent notation.
function walletAmount(raw: string) {
  const amount = Number(raw)
  if (
    !raw ||
    !Number.isFinite(amount) ||
    amount < 0 ||
    amount > Number.MAX_SAFE_INTEGER / 1e9
  ) {
    return null
  }
  const result = amount.toFixed(9)
  if (amount !== 0 && Number(result) === 0) return null
  return result
}

// Keep invalid edits visible and clear the submitted value. A stale valid
// amount must never be submitted after an invalid paste.
function KeyAmountInput(
  props: Omit<ComponentProps<'input'>, 'value' | 'onChange'> & {
    value: string
    onChange: (value: string) => void
  }
) {
  const { value, onChange, ...input } = props
  const config = useSystemConfigStore((s) => s.config.currency)
  const { currency } = useKeyCurrency()
  const rate = currency.exchangeRate
  const [draft, setDraft] = useState<{
    text: string
    usd: string
    rate: number
  }>()
  const current = Number(value) * rate
  const precision = Math.abs(current) < 1 ? 9 : 6
  const display = value === '' ? '' : String(Number(current.toFixed(precision)))
  const text =
    draft?.usd === value && draft.rate === rate ? draft.text : display
  return (
    <InputGroupInput
      {...input}
      type='text'
      inputMode='decimal'
      value={text}
      aria-invalid={input['aria-invalid'] || !!(text && !value)}
      onFocus={(event) => {
        if (Number(event.currentTarget.value) === 0) {
          event.currentTarget.select()
        }
      }}
      onChange={(event) => {
        const next = event.target.value
        const amount = Number(next)
        const converted = convertBillingCurrencyToUSD(amount, config)
        const valid =
          /^(\d+(\.\d*)?|\.\d+)$/.test(next) &&
          Number.isFinite(amount) &&
          Number.isFinite(converted) &&
          (converted > 0 || !/[1-9]/.test(next))
        const usd = valid ? String(converted) : ''
        setDraft({ text: next, usd, rate })
        onChange(usd)
      }}
    />
  )
}

export function KeyConfigForm(props: KeyFormProps & { canWrite: boolean }) {
  const { t } = useTranslation()
  const { money, currency, number } = useKeyCurrency()
  const { keys, batch } = props
  const item = keys[0]
  const schema = z
    .object({
      remark: z.string().max(64),
      tracking: z.boolean(),
      adjustment: z
        .object({ usd: z.string(), expected: z.string() })
        .optional(),
      discount: z
        .string()
        .refine(
          (v) =>
            (batch && !v) ||
            (/^\d+(\.\d{1,3})?$/.test(v) && Number(v) > 0 && Number(v) <= 10),
          t('Enter a multiplier between 0.001 and 10.')
        ),
      concurrency: z
        .string()
        .refine(
          (v) => !v || /^\d{1,6}$/.test(v),
          t('Enter a whole number from 0 to 999999.')
        ),
    })
    .superRefine((v, ctx) => {
      if (
        v.tracking &&
        v.adjustment &&
        walletAmount(v.adjustment.usd) === null
      ) {
        ctx.addIssue({
          code: 'custom',
          path: ['adjustment'],
          message: t('Invalid key balance amount'),
        })
      }
    })
  const initial = {
    remark: batch ? '' : item.remark,
    tracking: !batch && item.balance_enabled,
    discount: batch ? '' : String(Number((item.discount * 10).toFixed(3))),
    concurrency:
      batch || !item.max_concurrency ? '' : String(item.max_concurrency),
  }
  const form = useForm<z.infer<typeof schema>>({
    resolver: zodResolver(schema),
    values: initial,
    resetOptions: { keepDirtyValues: true },
  })
  const { errors, dirtyFields, isDirty } = form.formState
  const tracking = form.watch('tracking')
  const discount = Number(form.watch('discount'))
  const amount = Number(item.balance_usd) >= 0 ? item.balance_usd : ''
  const noChanges = batch
    ? !form.watch('discount') && !form.watch('concurrency')
    : !isDirty
  function save(values: z.infer<typeof schema>) {
    if (!props.canWrite || noChanges) return
    const request: Extract<MultiKeyUpdate, { action: 'configure_keys' }> = {
      action: 'configure_keys',
      operation_id: nanoid(24),
      key_ids: keys.map((key) => key.key_id),
    }
    if (!batch) {
      if (dirtyFields.remark) request.remark = values.remark.trim()
      if (dirtyFields.tracking) request.balance_enabled = values.tracking
      if (values.tracking && values.adjustment) {
        request.balance_usd = walletAmount(values.adjustment.usd) ?? undefined
        request.expected_balance_usd = values.adjustment.expected
      }
    }
    if (dirtyFields.discount && values.discount) {
      request.discount = Number((Number(values.discount) / 10).toFixed(4))
    }
    if (dirtyFields.concurrency && (!batch || values.concurrency)) {
      request.max_concurrency = Number(values.concurrency)
    }
    let description = t('Save settings for {{count}} key(s)?', {
      count: number(keys.length),
    })
    if (request.balance_usd !== undefined) {
      description = t('Change the balance from {{before}} to {{after}}?', {
        before: money(item.balance_usd),
        after: money(request.balance_usd),
      })
    }
    props.confirm({ request, description, onSuccess: () => form.reset() })
  }
  return (
    <form onSubmit={form.handleSubmit(save)}>
      <fieldset disabled={!props.canWrite} className='min-w-0 space-y-4'>
        {!batch && (
          <>
            <Input
              id='multi-key-remark'
              className='bg-card h-9'
              maxLength={64}
              {...form.register('remark')}
            />
            <div className='space-y-2'>
              <div className='flex flex-wrap items-center justify-between gap-1'>
                <label
                  htmlFor='multi-key-balance'
                  className='block font-medium'
                >
                  {t('Available balance')} ({currency.label})
                </label>
                <Controller
                  control={form.control}
                  name='tracking'
                  render={({ field }) => (
                    <label className='text-muted-foreground flex items-center gap-2 text-xs'>
                      {t('Balance tracking')}
                      <Switch
                        checked={field.value}
                        disabled={!props.canWrite}
                        onCheckedChange={(v) => {
                          field.onChange(v)
                          if (!v) form.resetField('adjustment')
                        }}
                      />
                    </label>
                  )}
                />
              </div>
              <InputGroup className='bg-card h-9'>
                <InputGroupAddon>{currency.symbol}</InputGroupAddon>
                <Controller
                  control={form.control}
                  name='adjustment'
                  render={({ field }) => (
                    <KeyAmountInput
                      id='multi-key-balance'
                      disabled={!tracking || !props.canWrite}
                      value={tracking ? (field.value?.usd ?? amount) : ''}
                      placeholder={
                        tracking ? money(item.balance_usd) : t('Unlimited')
                      }
                      aria-invalid={!!errors.adjustment}
                      onChange={(usd) =>
                        field.onChange({
                          usd,
                          expected: field.value?.expected ?? item.balance_usd,
                        })
                      }
                    />
                  )}
                />
              </InputGroup>
              {errors.adjustment && (
                <p role='alert' className='text-destructive text-xs'>
                  {errors.adjustment.message}
                </p>
              )}
            </div>
          </>
        )}
        <div className='grid grid-cols-2 items-start gap-3'>
          <div className='space-y-2'>
            <label htmlFor='multi-key-discount' className='block font-medium'>
              {t('Cost multiplier')}
            </label>
            <InputGroup className='bg-card h-9'>
              <InputGroupInput
                id='multi-key-discount'
                inputMode='decimal'
                aria-invalid={!!errors.discount}
                {...form.register('discount')}
              />
              <InputGroupAddon align='inline-end'>{t('/ 10')}</InputGroupAddon>
            </InputGroup>
            {errors.discount && (
              <p role='alert' className='text-destructive text-xs'>
                {errors.discount.message}
              </p>
            )}
          </div>
          <div className='space-y-2'>
            <label htmlFor='multi-key-max' className='block font-medium'>
              {t('Concurrency limit')}
            </label>
            <Input
              className='bg-card h-9'
              id='multi-key-max'
              inputMode='numeric'
              placeholder={batch ? '' : t('Unlimited')}
              aria-invalid={!!errors.concurrency}
              {...form.register('concurrency')}
            />
            {errors.concurrency && (
              <p role='alert' className='text-destructive text-xs'>
                {errors.concurrency.message}
              </p>
            )}
          </div>
        </div>
        <div className='bg-primary/[.07] text-foreground flex gap-2 rounded-lg p-3 text-xs leading-relaxed'>
          <Info className='text-primary mt-0.5 size-4' />
          <div>
            {tracking && (
              <p>
                {t(
                  'Set an upstream cost for each model. Keys with balance tracking skip models without a cost.'
                )}
              </p>
            )}
            {discount > 0 && discount <= 10 && (
              <p>
                {t(
                  'For an upstream cost of {{cost}}, this key pays {{charge}}.',
                  {
                    cost: money(10 / currency.exchangeRate),
                    charge: money(discount / currency.exchangeRate),
                  }
                )}
              </p>
            )}
            <p>
              {batch
                ? t(
                    'Leave fields blank to keep current settings. Enter 0 for unlimited concurrency.'
                  )
                : t('Leave concurrency blank for unlimited requests.')}
            </p>
          </div>
        </div>
        {props.canWrite ? (
          <div className='flex gap-3'>
            <Button
              type='button'
              variant='outline'
              size='lg'
              className='flex-1'
              onClick={() => form.reset(initial)}
            >
              {t('Reset')}
            </Button>
            <Button
              type='submit'
              size='lg'
              className='flex-2'
              disabled={noChanges}
            >
              <Check />
              {t('Save configuration')}
            </Button>
          </div>
        ) : (
          <p className='text-muted-foreground text-xs'>
            {t('No permission to perform this action')}
          </p>
        )}
      </fieldset>
    </form>
  )
}

export function KeyTopUpForm(props: KeyFormProps) {
  const { t } = useTranslation()
  const { money, currency, number } = useKeyCurrency()
  const schema = z.object({
    amount: z
      .string()
      .refine(
        (raw) => Number(walletAmount(raw)) > 0,
        t('Invalid key balance amount')
      ),
    note: z.string().max(256),
  })
  const form = useForm<z.infer<typeof schema>>({
    resolver: zodResolver(schema),
    defaultValues: { amount: '', note: '' },
  })
  const amount = Number(walletAmount(form.watch('amount')))
  const total = amount * props.keys.length
  const before = props.keys.reduce(
    (sum, key) => sum + Number(key.balance_usd),
    0
  )
  function submit(values: z.infer<typeof schema>) {
    const usd = walletAmount(values.amount)
    if (!usd || !Number(usd)) return
    props.confirm({
      request: {
        action: 'recharge_keys',
        operation_id: nanoid(24),
        key_ids: props.keys.map((key) => key.key_id),
        amount_usd: usd,
        note: values.note.trim(),
      },
      description: t(
        'Top up {{count}} key(s) by {{amount}} each for a total of {{total}}?',
        {
          count: number(props.keys.length),
          amount: money(usd),
          total: money(Number(usd) * props.keys.length),
        }
      ),
      onSuccess: () => form.reset(),
    })
  }
  return (
    <form className='space-y-4' onSubmit={form.handleSubmit(submit)}>
      <div className='flex flex-wrap items-center justify-between gap-1 border-b pb-4'>
        <div className='min-w-0'>
          <p className='text-muted-foreground text-xs'>
            {t('Current balance')}
          </p>
          <strong className='text-lg wrap-anywhere'>{money(before)}</strong>
        </div>
        <ArrowRight className='text-muted-foreground size-4' />
        <div className='min-w-0'>
          <p className='text-muted-foreground text-xs'>
            {t('Balance after top-up')}
          </p>
          <strong className='text-lg wrap-anywhere'>
            {money(before + total)}
          </strong>
        </div>
      </div>
      <div className='space-y-2'>
        <label className='block' htmlFor='multi-key-topup'>
          {props.batch ? t('Amount per key') : t('Top-up amount')} (
          {currency.label})
        </label>
        <InputGroup className='bg-card h-9'>
          <InputGroupAddon>{currency.symbol}</InputGroupAddon>
          <Controller
            control={form.control}
            name='amount'
            render={({ field }) => (
              <KeyAmountInput
                id='multi-key-topup'
                placeholder='0.00'
                value={field.value}
                aria-invalid={!!form.formState.errors.amount}
                onChange={field.onChange}
              />
            )}
          />
        </InputGroup>
        {form.formState.errors.amount && (
          <p role='alert' className='text-destructive text-xs'>
            {form.formState.errors.amount.message}
          </p>
        )}
        <div className='flex flex-wrap gap-1.5'>
          {[50, 100, 200, 500].map((v) => (
            <Button
              type='button'
              variant='outline'
              size='sm'
              className='flex-1'
              key={v}
              onClick={() =>
                form.setValue('amount', String(v / currency.exchangeRate), {
                  shouldValidate: true,
                })
              }
            >
              {money(v / currency.exchangeRate)}
            </Button>
          ))}
        </div>
      </div>
      <div className='space-y-2'>
        <label className='block' htmlFor='multi-key-note'>
          {t('Top-up note')}
        </label>
        <Input
          id='multi-key-note'
          className='bg-card h-9'
          maxLength={256}
          placeholder={t('Optional')}
          {...form.register('note')}
        />
      </div>
      <p className='text-muted-foreground text-xs'>
        {t('Topping up does not re-enable disabled keys.')}
      </p>
      <Button
        type='submit'
        size='lg'
        className='w-full'
        disabled={!form.watch('amount')}
      >
        <CreditCard />
        {t('Confirm top-up')}
        {props.batch && money(total)}
      </Button>
    </form>
  )
}
