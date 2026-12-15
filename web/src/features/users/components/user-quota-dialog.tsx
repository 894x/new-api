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

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { getCurrencyDisplay, getCurrencyLabel } from '@/lib/currency'
import {
  formatLogQuota,
  formatQuota,
  parseQuotaFromDollars,
} from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import { cn } from '@/lib/utils'

import { adjustUserQuota } from '../api'
import type { QuotaAdjustMode } from '../types'

interface UserQuotaDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  userId: number
  currentQuota: number
  creditLimit?: number
  onSuccess: () => void
}

export function UserQuotaDialog(props: UserQuotaDialogProps) {
  const { t } = useTranslation()
  const [mode, setMode] = useState<QuotaAdjustMode>('add')
  const [amount, setAmount] = useState('')
  const [loading, setLoading] = useState(false)

  const { meta: currencyMeta } = getCurrencyDisplay()
  const currencyLabel = getCurrencyLabel()
  const tokensOnly = currencyMeta.kind === 'tokens'

  const amountValue = Number.parseFloat(amount) || 0
  const quotaValue = parseQuotaFromDollars(Math.abs(amountValue))
  const isCredit = props.creditLimit !== undefined
  const invalidCredit =
    isCredit &&
    (!amount.trim() ||
      !Number.isFinite(Number(amount)) ||
      amountValue < 0 ||
      !Number.isSafeInteger(quotaValue) ||
      (amountValue > 0 && quotaValue === 0) ||
      (tokensOnly && !Number.isInteger(amountValue)))
  const errorMessage = isCredit
    ? t('Failed to set credit limit')
    : t('Failed to adjust quota')

  const getPreviewText = () => {
    if (props.creditLimit !== undefined) {
      const limit = formatLogQuota(props.creditLimit)
      return invalidCredit ? limit : `${limit} → ${formatLogQuota(quotaValue)}`
    }
    const current = props.currentQuota
    const val = quotaValue
    switch (mode) {
      case 'add':
        return `${t('Current quota')}: ${formatQuota(current)}  +${formatQuota(val)} = ${formatQuota(current + val)}`
      case 'subtract':
        return `${t('Current quota')}: ${formatQuota(current)}  -${formatQuota(val)} = ${formatQuota(current - val)}`
      case 'override': {
        const overrideQuota = parseQuotaFromDollars(amountValue)
        return `${t('Current quota')}: ${formatQuota(current)} → ${formatQuota(overrideQuota)}`
      }
      default:
        return ''
    }
  }

  const handleConfirm = async () => {
    if (loading || invalidCredit) return
    if (!isCredit && mode !== 'override' && quotaValue <= 0) return

    setLoading(true)
    try {
      const value =
        mode === 'override' ? parseQuotaFromDollars(amountValue) : quotaValue
      const result = await adjustUserQuota(
        isCredit
          ? {
              id: props.userId,
              action: 'set_credit_limit',
              credit_limit: quotaValue,
            }
          : {
              id: props.userId,
              action: 'add_quota',
              mode,
              value: mode === 'override' ? value : Math.abs(value),
            }
      )
      if (result.success) {
        toast.success(
          isCredit
            ? t('Credit limit updated')
            : t('Quota adjusted successfully')
        )
        setAmount('')
        setMode('add')
        props.onOpenChange(false)
        props.onSuccess()
      } else {
        handleServerError(result, errorMessage)
      }
    } catch (e: unknown) {
      handleServerError(e, errorMessage)
    } finally {
      setLoading(false)
    }
  }

  const handleCancel = () => {
    setAmount('')
    setMode('add')
    props.onOpenChange(false)
  }

  const placeholder = tokensOnly
    ? t('Enter amount in tokens')
    : t('Enter amount in {{currency}}', { currency: currencyLabel })

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={isCredit ? t('Set credit limit') : t('Adjust Quota')}
      description={
        isCredit
          ? t(
              'Balance is used first. Top-ups and refunds repay outstanding credit first. Set the limit to 0 to stop new borrowing.'
            )
          : t('Select an operation mode and enter the amount')
      }
      contentHeight='auto'
      bodyClassName='space-y-4'
      footer={
        <>
          <Button variant='outline' onClick={handleCancel}>
            {t('Cancel')}
          </Button>
          <Button onClick={handleConfirm} disabled={loading || invalidCredit}>
            {loading ? t('Processing...') : t('Confirm')}
          </Button>
        </>
      }
    >
      <div className='space-y-4'>
        <div className='text-muted-foreground text-sm'>{getPreviewText()}</div>

        {!isCredit && (
          <div className='space-y-2'>
            <Label>{t('Mode')}</Label>
            <div className='flex gap-1'>
              {(['add', 'subtract', 'override'] as const).map((m) => (
                <Button
                  key={m}
                  type='button'
                  variant='outline'
                  size='sm'
                  className={cn(
                    mode === m &&
                      'bg-primary text-primary-foreground hover:bg-primary/90 hover:text-primary-foreground'
                  )}
                  onClick={() => {
                    setMode(m)
                    setAmount('')
                  }}
                >
                  {m === 'add' && t('Add')}
                  {!(m === 'add') && m === 'subtract' && t('Subtract')}
                  {!(m === 'add') && !(m === 'subtract') && t('Override')}
                </Button>
              ))}
            </div>
          </div>
        )}

        <div className='space-y-2'>
          <Label htmlFor='user-quota-amount'>
            {isCredit ? t('Credit limit') : t('Amount')} ({currencyLabel})
          </Label>
          <Input
            id='user-quota-amount'
            disabled={loading}
            aria-invalid={invalidCredit && !!amount}
            aria-describedby={
              invalidCredit && amount ? 'credit-limit-error' : undefined
            }
            type='number'
            step={tokensOnly ? 1 : 0.000001}
            min={mode === 'override' ? undefined : 0}
            placeholder={placeholder}
            value={amount}
            onChange={(e) => setAmount(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') {
                e.preventDefault()
                void handleConfirm()
              }
            }}
          />
          {invalidCredit && amount && (
            <p id='credit-limit-error' className='text-destructive text-sm'>
              {t('Enter a valid non-negative credit limit.')}
            </p>
          )}
        </div>
      </div>
    </Dialog>
  )
}
