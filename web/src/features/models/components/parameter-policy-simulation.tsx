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
import { useMutation } from '@tanstack/react-query'
import { useForm, Controller } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import type { z } from 'zod'

import { StaticDataTable } from '@/components/data-table'
import { JsonCodeEditor } from '@/components/json-code-editor'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { getServerErrorMessage } from '@/lib/server-error-message'

import { simulationSchema } from '../lib/parameter-policy'
import {
  simulatePolicy,
  type ParameterPolicyRelease,
  type PolicySimulation,
} from '../parameter-policy-api'

export function ParameterPolicySimulation(props: {
  draft: ParameterPolicyRelease
  groups: string[]
  group?: string
}) {
  const { t } = useTranslation()
  const simulation = useMutation({
    mutationFn: simulatePolicy,
    retry: false,
    gcTime: 0,
    meta: { errorToast: false },
  })
  const form = useForm<
    z.input<typeof simulationSchema>,
    unknown,
    z.output<typeof simulationSchema>
  >({
    resolver: zodResolver(simulationSchema),
    defaultValues: {
      user: String(props.draft.user_id),
      group: props.group ?? 'auto',
      path: '/v1/chat/completions',
      body: JSON.stringify(
        {
          model: props.draft.model.model,
          temperature: 0.7,
          messages: [{ role: 'user', content: 'Hello' }],
        },
        null,
        2
      ),
    },
  })
  const errors = form.formState.errors
  const run = form.handleSubmit((values) => {
    simulation.mutate({
      draft: props.draft,
      user_id: Number(values.user),
      group: values.group,
      request_path: values.path,
      body: values.body,
    })
  })
  return (
    <div className='space-y-4'>
      <Alert>
        <AlertDescription>
          {t(
            'Use a sanitized example. Simulation sends no upstream request and does not reserve quota or download media.'
          )}
        </AlertDescription>
      </Alert>
      <div className='grid gap-3 sm:grid-cols-3'>
        <Field>
          <FieldLabel htmlFor='simulation-user'>{t('User ID')}</FieldLabel>
          <Input
            id='simulation-user'
            type='number'
            min={0}
            step={1}
            readOnly={!!props.draft.user_id}
            disabled={simulation.isPending}
            aria-invalid={!!errors.user}
            {...form.register('user', { onChange: () => simulation.reset() })}
          />
          {errors.user && (
            <p role='alert' className='text-destructive text-sm'>
              {t('Invalid user ID')}
            </p>
          )}
        </Field>
        <Field>
          <FieldLabel htmlFor='simulation-group'>{t('API group')}</FieldLabel>
          <Controller
            control={form.control}
            name='group'
            render={({ field }) => (
              <Combobox
                id='simulation-group'
                aria-label={t('API group')}
                options={['auto', ...props.groups].map((value) => ({
                  label: value,
                  value,
                }))}
                value={field.value}
                disabled={simulation.isPending}
                onValueChange={(value) => {
                  if (value) {
                    field.onChange(value)
                    simulation.reset()
                  }
                }}
              />
            )}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor='simulation-path'>{t('Request path')}</FieldLabel>
          <Input
            id='simulation-path'
            disabled={simulation.isPending}
            aria-invalid={!!errors.path}
            {...form.register('path', { onChange: () => simulation.reset() })}
          />
          {errors.path && (
            <p role='alert' className='text-destructive text-sm'>
              {t('Invalid request path')}
            </p>
          )}
        </Field>
      </div>
      <Controller
        control={form.control}
        name='body'
        render={({ field }) => (
          <JsonCodeEditor
            ariaLabel={t('Example request body')}
            value={field.value}
            disabled={simulation.isPending}
            aria-invalid={!!errors.body}
            onChange={(value) => {
              field.onChange(value)
              simulation.reset()
            }}
          />
        )}
      />
      {errors.body && (
        <p role='alert' className='text-destructive text-sm'>
          {t('Enter a JSON object.')}
        </p>
      )}
      <Button
        type='button'
        disabled={simulation.isPending}
        onClick={() => void run()}
      >
        {t('Run simulation')}
      </Button>
      {simulation.isError && (
        <Alert variant='destructive'>
          <AlertDescription>
            {getServerErrorMessage(simulation.error, t('Operation failed'))}
          </AlertDescription>
        </Alert>
      )}
      {simulation.data && <SimulationResult result={simulation.data} />}
    </div>
  )
}

function SimulationResult(props: { result: PolicySimulation }) {
  const { t } = useTranslation()
  if (!props.result.groups?.length) return <p>{t('No available channels')}</p>
  return (
    <div aria-live='polite' className='space-y-4'>
      {props.result.groups.map((group) => (
        <section
          key={group.group}
          className='min-w-0 space-y-3 rounded-lg border p-3'
        >
          <h3 className='flex flex-wrap items-center gap-2 text-sm font-medium'>
            {group.group}
            {group.error === 'Unverified' ? (
              <Badge variant='outline'>{t('Unverified')}</Badge>
            ) : (
              <Badge variant={group.admitted ? 'secondary' : 'destructive'}>
                {group.admitted ? t('Admitted') : t('Rejected')}
              </Badge>
            )}
          </h3>
          {group.error && group.error !== 'Unverified' && (
            <p className='text-destructive text-sm break-words'>
              {t(group.error)}
            </p>
          )}
          {group.normalized && (
            <>
              <p className='text-muted-foreground text-xs'>
                {t('Normalized request')}
              </p>
              <pre className='bg-muted max-h-48 overflow-auto rounded-md p-2 text-xs break-all whitespace-pre-wrap'>
                {JSON.stringify(group.normalized, null, 2)}
              </pre>
            </>
          )}
          {(group.admitted || !!group.channels?.length) && (
            <StaticDataTable
              tableProps={{ 'aria-label': t('Channel checks') }}
              data={group.channels ?? []}
              getRowKey={(entry) => entry.channel_id}
              emptyContent={t('No available channels')}
              columns={[
                {
                  id: 'id',
                  header: t('Channel ID'),
                  cell: (entry) => `#${entry.channel_id}`,
                },
                {
                  id: 'legacy',
                  header: `V1 · ${t('Channel selection')}`,
                  cell: (entry) => {
                    if (entry.legacy_eligible === undefined) {
                      return t('Unverified')
                    }
                    return entry.legacy_eligible ? t('Eligible') : t('Excluded')
                  },
                },
                {
                  id: 'eligible',
                  header: `V2 · ${t('Channel selection')}`,
                  cell: (entry) =>
                    group.admitted ? (
                      <span>
                        {entry.eligible ? t('Eligible') : t('Excluded')}
                      </span>
                    ) : (
                      '—'
                    ),
                },
                {
                  id: 'status',
                  header: t('Final validation'),
                  cell: (entry) => {
                    if (entry.error === 'Unverified') return t('Unverified')
                    if (entry.error) {
                      return (
                        <span className='text-destructive break-words whitespace-normal'>
                          {t(entry.error)}
                        </span>
                      )
                    }
                    if (!entry.eligible) return '—'
                    return entry.verified ? t('Verified') : t('Unverified')
                  },
                },
                {
                  id: 'legacyBody',
                  header: `V1 · ${t('Estimated upstream request')}`,
                  cell: (entry) =>
                    entry.legacy_final ? (
                      <pre className='max-h-40 max-w-prose min-w-40 overflow-auto text-xs break-all whitespace-pre-wrap'>
                        {JSON.stringify(entry.legacy_final, null, 2)}
                      </pre>
                    ) : (
                      '—'
                    ),
                },
                {
                  id: 'body',
                  header: `V2 · ${t('Estimated upstream request')}`,
                  cell: (entry) =>
                    entry.final ? (
                      <pre className='max-h-40 max-w-prose min-w-40 overflow-auto text-xs break-all whitespace-pre-wrap'>
                        {JSON.stringify(entry.final, null, 2)}
                      </pre>
                    ) : (
                      '—'
                    ),
                },
              ]}
            />
          )}
        </section>
      ))}
    </div>
  )
}
