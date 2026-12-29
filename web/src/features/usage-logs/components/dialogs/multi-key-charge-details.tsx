import { useTranslation } from 'react-i18next'

import { useKeyCurrency } from '@/features/channels/hooks/use-key-currency'

import type { MultiKeyCharge } from '../../types'
import { DetailRow, DetailSection } from './log-detail-layout'

export function MultiKeyChargeDetails(props: { charge: MultiKeyCharge }) {
  const { t } = useTranslation()
  const { money, number, discount } = useKeyCurrency()

  const charge = props.charge
  const states = {
    pending: t('Awaiting settlement'),
    settled: t('Settled'),
    unknown: t('Cost unavailable'),
    failed: t('Settlement failed'),
  }
  const routes = {
    prefix: t('Prefix cache routing'),
    polling: t('Polling'),
    random: t('Random'),
    pinned: t('Pinned key'),
  }
  const amounts = [
    [t('Upstream cost'), charge.cost_usd],
    [t('Key charge'), charge.charged_usd],
    [t('Balance before charge'), charge.before_usd],
    [t('Balance after charge'), charge.after_usd],
  ] as const

  return (
    <DetailSection label={t('Upstream key settlement')}>
      <DetailRow label={t('Key ID')} value={charge.key_id} mono />
      {charge.nickname && (
        <DetailRow label={t('Key remark')} value={charge.nickname} />
      )}
      {charge.route && (
        <DetailRow
          label={t('Routing reason')}
          value={routes[charge.route] ?? t('Unknown')}
        />
      )}
      {charge.concurrency != null && (
        <DetailRow
          label={t('Concurrency at dispatch')}
          value={number(charge.concurrency)}
          mono
        />
      )}
      <DetailRow
        label={t('Status')}
        value={states[charge.state] ?? t('Unknown')}
      />
      {Number.isFinite(charge.discount) && (
        <DetailRow
          label={t('Cost multiplier')}
          value={discount(charge.discount)}
          mono
        />
      )}
      {amounts.map(([label, value]) => {
        if (
          typeof value !== 'string' ||
          !value.trim() ||
          !Number.isFinite(Number(value))
        ) {
          return null
        }
        return <DetailRow key={label} label={label} value={money(value)} mono />
      })}
    </DetailSection>
  )
}
