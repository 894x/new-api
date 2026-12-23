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
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { useState, useEffect, useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { StaticDataTable } from '@/components/data-table'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import { ModelPriceCell } from '@/features/pricing/components/model-price-cell'
import { usePricingData } from '@/features/pricing/hooks/use-pricing-data'
import type { BillingUsageSchema } from '@/features/pricing/types'
import { GroupModelPriceEditor } from '@/features/system-settings/models/group-model-price-editor'
import {
  groupModelPricesSchema,
  type GroupModelPrice,
  type GroupModelPriceDraft,
} from '@/features/system-settings/models/lib/group-model-prices'
import { api } from '@/lib/api'
import {
  getServerErrorMessage,
  requireServerSuccess,
} from '@/lib/server-error-message'

import { useCanEditModelPricing } from './api'
import { ModelPricingPanel } from './model-pricing-panel'

type GroupPrices = {
  groups: string[]
  prices: GroupModelPrice[]
  schema?: BillingUsageSchema
  version: string
}
const path = '/api/option/model_pricing/groups'

function ModelGroupPriceForm(props: {
  modelName: string
  onDirtyChange: (dirty: boolean) => void
  onClose: () => void
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const key = ['model-group-prices', props.modelName]
  const query = useQuery({
    queryKey: key,
    queryFn: async (): Promise<GroupPrices> =>
      requireServerSuccess(
        (await api.get(path, { params: { model: props.modelName } })).data
      ).data,
  })
  const fields = useRef<HTMLFieldSetElement>(null)
  const [draft, setDraft] = useState<{
    version: string
    prices: GroupModelPriceDraft[]
  } | null>(null)
  const save = useMutation({
    mutationFn: async (input: {
      prices: GroupModelPrice[]
      expected_version: string
    }): Promise<GroupPrices> =>
      requireServerSuccess(
        (await api.patch(path, { model: props.modelName, ...input })).data
      ).data,
    onSuccess: async (updated) => {
      client.setQueryData(key, updated)
      await Promise.all(
        [
          ['pricing'],
          ['system-options'],
          ['models'],
          ['token-cost-pricing'],
        ].map((queryKey) => client.invalidateQueries({ queryKey }))
      )
      toast.success(t('Model pricing saved'))
      props.onClose()
    },
  })
  if (query.isError) {
    return (
      <ErrorState
        description={query.error.message}
        onRetry={() => void query.refetch()}
        action={<Button onClick={props.onClose}>{t('Cancel')}</Button>}
      />
    )
  }
  if (!query.data) return <LoadingState />
  const current = query.data
  const prices = draft?.prices ?? current.prices
  const parsed = groupModelPricesSchema.safeParse(prices)
  const stale = draft && draft.version !== current.version
  return (
    <div className='flex min-h-0 flex-1 flex-col gap-3 p-4'>
      <div className='min-h-0 flex-1 overflow-auto'>
        <fieldset ref={fields} disabled={save.isPending} className='min-w-0'>
          <GroupModelPriceEditor
            modelName={props.modelName}
            groups={current.groups}
            schema={current.schema ?? {}}
            value={prices}
            onChange={(next) => {
              const changed =
                JSON.stringify(next) !== JSON.stringify(current.prices)
              props.onDirtyChange(changed)
              setDraft(
                changed
                  ? { version: draft?.version ?? current.version, prices: next }
                  : null
              )
            }}
          />
        </fieldset>
        {!parsed.success && (
          <p role='alert' className='text-destructive mt-2 text-sm'>
            {t('Enter valid group model prices without duplicate rows')}
          </p>
        )}
        {(stale || save.isError) && (
          <div
            role='alert'
            className='text-destructive mt-2 flex flex-wrap items-center gap-2 text-sm'
          >
            {save.error
              ? getServerErrorMessage(save.error)
              : t('Model prices have changed. Reload before saving.')}
            <Button
              variant='outline'
              onClick={() => {
                setDraft(null)
                props.onDirtyChange(false)
                save.reset()
                void query.refetch()
              }}
            >
              {t('Reload pricing')}
            </Button>
          </div>
        )}
      </div>
      <div className='flex flex-wrap justify-end gap-2'>
        <Button
          type='button'
          variant='outline'
          disabled={save.isPending}
          onClick={props.onClose}
        >
          {t('Cancel')}
        </Button>
        <Button
          type='button'
          disabled={!draft || !parsed.success || !!stale || save.isPending}
          onClick={() => {
            const invalid =
              fields.current?.querySelector<HTMLInputElement>('input:invalid')
            if (invalid) {
              invalid.reportValidity()
              return
            }
            if (draft && parsed.success) {
              save.mutate({
                prices: parsed.data,
                expected_version: draft.version,
              })
            }
          }}
        >
          {t('Save group prices')}
        </Button>
      </div>
    </div>
  )
}

function CatalogPrices(props: { modelName: string; onEdit: () => void }) {
  const { t } = useTranslation()
  const catalog = usePricingData(true, 'catalog', { errorToast: false })
  const model = catalog.models.find(
    (item) => item.model_name === props.modelName
  )
  return (
    <section
      className='space-y-3 rounded-xl border p-3'
      aria-label={t('Model square prices')}
    >
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <h3 className='font-medium'>{t('Model square prices')}</h3>
        <Button
          type='button'
          size='sm'
          variant='outline'
          onClick={props.onEdit}
        >
          {t('Edit key group prices')}
        </Button>
      </div>
      {catalog.error && (
        <Button
          type='button'
          variant='outline'
          onClick={() => void catalog.refetch()}
        >
          {t('Failed to load model pricing')} · {t('Retry')}
        </Button>
      )}
      {catalog.isLoading && <p role='status'>{t('Loading...')}</p>}
      {!catalog.error && !catalog.isLoading && !model && (
        <p className='text-muted-foreground text-sm'>{t('Not listed')}</p>
      )}
      {model && (
        <StaticDataTable
          data={model.enable_groups}
          getRowKey={(group) => group}
          columns={[
            {
              id: 'group',
              header: t('Key group'),
              cell: (group) => (
                <span className='break-all whitespace-normal'>{group}</span>
              ),
            },
            {
              id: 'price',
              header: t('Price'),
              cell: (group) => (
                <ModelPriceCell
                  model={model}
                  options={{
                    selectedGroup: group,
                    priceRate: catalog.priceRate,
                    usdExchangeRate: catalog.usdExchangeRate,
                    tokenUnit: 'M',
                  }}
                />
              ),
            },
          ]}
        />
      )}
    </section>
  )
}

export function ModelPriceManagement(props: {
  modelName: string
  onDirtyChange: (dirty: boolean) => void
}) {
  const { t } = useTranslation()
  const canEdit = useCanEditModelPricing()
  const [baseDirty, setBaseDirty] = useState(false)
  const [groupsDirty, setGroupsDirty] = useState(false)
  const [editGroups, setEditGroups] = useState(false)
  const onDirtyChange = props.onDirtyChange
  useEffect(() => {
    onDirtyChange(baseDirty || groupsDirty)
  }, [onDirtyChange, baseDirty, groupsDirty])
  if (!canEdit) {
    return (
      <p className='text-muted-foreground p-6 text-sm'>
        {t('Model pricing is managed by a super administrator.')}
      </p>
    )
  }
  return (
    <div className='flex min-h-0 flex-1 flex-col text-sm'>
      <div
        hidden={editGroups}
        className={editGroups ? 'hidden' : 'flex min-h-0 flex-1 flex-col'}
      >
        <ModelPricingPanel
          modelName={props.modelName}
          onDirtyChange={setBaseDirty}
          header={
            <CatalogPrices
              modelName={props.modelName}
              onEdit={() => setEditGroups(true)}
            />
          }
        />
      </div>
      {editGroups && (
        <ModelGroupPriceForm
          modelName={props.modelName}
          onDirtyChange={setGroupsDirty}
          onClose={() => {
            setEditGroups(false)
            setGroupsDirty(false)
          }}
        />
      )}
    </div>
  )
}
