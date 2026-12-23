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
import { useTranslation } from 'react-i18next'

import { StaticDataTable } from '@/components/data-table'
import { EmptyState } from '@/components/empty-state'
import { GroupBadge } from '@/components/group-badge'
import { StatusBadge } from '@/components/status-badge'
import { ModelRoutingOverridesEditor } from '@/features/channels/components/model-routing-overrides-editor'
import {
  ADMIN_PERMISSION_ACTIONS,
  ADMIN_PERMISSION_RESOURCES,
  hasPermission,
} from '@/lib/admin-permissions'
import { useAuthStore } from '@/stores/auth-store'

import type { Model } from '../types'
import { ModelSquareStatus } from './model-square-status'

export function ModelConnections(props: {
  model: Model
  modelName: string
  active: boolean
  onDirtyChange: (dirty: boolean) => void
}) {
  const { t } = useTranslation()
  const canReadChannels = useAuthStore((state) =>
    hasPermission(
      state.auth.user,
      ADMIN_PERMISSION_RESOURCES.CHANNEL,
      ADMIN_PERMISSION_ACTIONS.READ
    )
  )
  return (
    <div className='min-w-0 space-y-4 p-4'>
      <p className='text-muted-foreground text-sm'>
        {t(
          'Channel availability and group access are derived from enabled channels. Importing metadata does not create a callable channel.'
        )}
      </p>
      <ModelSquareStatus model={props.model} detail />
      {(!props.modelName || !canReadChannels) && (
        <section className='space-y-3'>
          <h3 className='font-medium'>{t('Bound Channels')}</h3>
          {props.model.bound_channels?.length ? (
            <StaticDataTable
              data={props.model.bound_channels}
              columns={[
                {
                  id: 'name',
                  header: t('Channel'),
                  cell: (channel) => channel.name,
                },
                {
                  id: 'type',
                  header: t('Type'),
                  cell: (channel) => channel.type,
                },
              ]}
            />
          ) : (
            <EmptyState title={t('No available channels')} />
          )}
        </section>
      )}
      <div className='grid gap-3 sm:grid-cols-2'>
        <section className='space-y-2'>
          <h3 className='font-medium'>{t('Enable Groups')}</h3>
          <div className='flex flex-wrap gap-2'>
            {props.model.enable_groups?.map((group) => (
              <GroupBadge key={group} group={group} />
            ))}
            {!props.model.enable_groups?.length && (
              <span className='text-muted-foreground text-sm'>
                {t('No enabled groups')}
              </span>
            )}
          </div>
        </section>
        <section className='space-y-2'>
          <h3 className='font-medium'>{t('Supported endpoints')}</h3>
          <div className='flex flex-wrap gap-2'>
            {props.model.supported_endpoints?.map((endpoint) => (
              <StatusBadge key={endpoint} variant='neutral' label={endpoint} />
            ))}
            {!props.model.supported_endpoints?.length && (
              <span className='text-muted-foreground text-sm'>
                {t('No endpoints inferred from channels')}
              </span>
            )}
          </div>
        </section>
      </div>
      {props.model.name_rule !== 0 && !props.modelName && (
        <section className='space-y-3'>
          <h3 className='font-medium'>{t('Matched models')}</h3>
          <div className='flex flex-wrap gap-2'>
            {props.model.matched_models?.map((name) => (
              <StatusBadge key={name} variant='neutral' label={name} />
            ))}
          </div>
        </section>
      )}
      {props.modelName && canReadChannels && (
        <ModelRoutingOverridesEditor
          model={props.modelName}
          active={props.active}
          showAllInitially
          onDirtyChange={props.onDirtyChange}
        />
      )}
    </div>
  )
}
