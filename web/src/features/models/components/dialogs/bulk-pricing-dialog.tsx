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
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { useCanEditModelPricing } from '@/features/model-pricing/api'
import {
  pricingDefaults,
  getModelDefaults,
  getGroupDefaults,
} from '@/features/system-settings/billing/pricing-defaults'
import { SettingsPageProvider } from '@/features/system-settings/components/settings-page-context'
import {
  getOptionValue,
  useSystemOptions,
} from '@/features/system-settings/hooks/use-system-options'
import { RatioSettingsCard } from '@/features/system-settings/models/ratio-settings-card'

function BulkRetailPrices() {
  const options = useSystemOptions()
  const settings = useMemo(
    () => getOptionValue(options.data?.data, pricingDefaults),
    [options.data]
  )
  const modelDefaults = useMemo(() => getModelDefaults(settings), [settings])
  const groupDefaults = useMemo(() => getGroupDefaults(settings), [settings])
  const [actions, setActions] = useState<HTMLDivElement | null>(null)
  const [tabs, setTabs] = useState<HTMLSpanElement | null>(null)
  if (options.error) {
    return (
      <ErrorState
        description={options.error.message}
        onRetry={() => void options.refetch()}
      />
    )
  }
  if (!options.data) return <LoadingState />
  return (
    <SettingsPageProvider
      actionsContainer={actions}
      titleStatusContainer={tabs}
    >
      <div className='flex flex-wrap items-center justify-between gap-3'>
        <span ref={setTabs} className='min-w-0' />
        <div ref={setActions} />
      </div>
      <RatioSettingsCard
        titleKey='Retail prices'
        modelDefaults={modelDefaults}
        groupDefaults={groupDefaults}
        toolPricesDefault={settings['tool_price_setting.prices']}
        visibleTabs={['models', 'unset-models', 'tool-prices']}
      />
    </SettingsPageProvider>
  )
}

export default function BulkPricingDialog(props: { onClose: () => void }) {
  const { t } = useTranslation()
  const canEdit = useCanEditModelPricing()
  if (!canEdit) return null
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) props.onClose()
      }}
      title={t('Bulk retail pricing')}
      contentClassName='sm:max-w-[94vw]'
      contentHeight='78vh'
      bodyClassName='flex h-full min-h-0 flex-col gap-3'
    >
      <BulkRetailPrices />
    </Dialog>
  )
}
