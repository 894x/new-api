import { useTranslation } from 'react-i18next'

import { policyLabel } from '@/features/system-settings/request-policies/policy-label'

import type { getChannelChain } from '../lib/channel-chain'

export function ChannelChain(props: {
  chain: NonNullable<ReturnType<typeof getChannelChain>>
}) {
  const { t } = useTranslation()
  return (
    <span
      role='group'
      aria-label={t('Retry Chain')}
      className='leading-6 wrap-anywhere'
    >
      {props.chain.steps.map((step) => (
        <span key={step.selection}>
          {step.selection > 1 && ' → '}
          <span className='inline-block max-w-full align-top'>
            <span className='font-mono'>{step.id}</span>
            {step.skip && (
              <span className='ml-1 rounded bg-amber-100 px-1 py-0.5 font-medium text-amber-900 dark:bg-amber-950 dark:text-amber-200'>
                {policyLabel(t, step.skip)}
              </span>
            )}
          </span>
        </span>
      ))}
    </span>
  )
}
