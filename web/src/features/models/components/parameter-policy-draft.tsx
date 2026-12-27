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

import { StaticDataTable } from '@/components/data-table'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Combobox } from '@/components/ui/combobox'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ParamOverrideEditorDialog } from '@/features/channels/components/dialogs/param-override-editor-dialog'
import { ParameterCapabilityEditorDialog } from '@/features/channels/components/dialogs/parameter-capability-editor-dialog'
import { ParameterOverview } from '@/features/channels/components/parameter-overview'
import { capabilityLabel } from '@/features/channels/lib/parameter-capabilities'

import {
  compareAdmission,
  policyHints,
  policyPreview,
  updateDraft,
  type PolicyTarget,
} from '../lib/parameter-policy'
import { releaseTarget, type PolicyLocation } from '../lib/parameter-release'
import type {
  ParameterPolicyRelease,
  PolicySources,
  UserBodyPolicy,
} from '../parameter-policy-api'

interface DraftProps {
  location?: PolicyLocation
  draft: ParameterPolicyRelease
  sources: PolicySources
  groups: string[]
  onChange: (draft: ParameterPolicyRelease) => void
}

export function ParameterPolicyDraft(props: DraftProps) {
  const { t } = useTranslation()
  const [target, setTarget] = useState<PolicyTarget>(() => {
    const selected = releaseTarget(
      props.draft,
      props.location ?? { scope: 'model' }
    )
    if (selected.scope === 'user' && selected.index < 0) {
      return { scope: 'model' }
    }
    if (
      selected.scope === 'channel' &&
      !props.draft.channels?.[selected.channelId]
    ) {
      return { scope: 'model' }
    }
    return selected
  })
  const [adding, setAdding] = useState(false)
  const [editor, setEditor] = useState<'capabilities' | 'overrides' | null>(
    null
  )
  const draft = props.draft
  const targets: { label: string; target: PolicyTarget }[] = [
    {
      label: `${t('Model default')} · ${draft.model.model}`,
      target: { scope: 'model' },
    },
  ]
  for (const [userId, policies] of Object.entries(draft.users ?? {})) {
    for (const [index, policy] of policies.entries()) {
      targets.push({
        label: `${t('User')} #${userId} · ${policy.routing_group} · ${
          policy.model
        }`,
        target: { scope: 'user', userId, index },
      })
    }
  }
  for (const [channelId, channel] of Object.entries(draft.channels ?? {})) {
    targets.push({
      label: `${t('Channel')} #${channelId} · ${channel.upstream_model}`,
      target: { scope: 'channel', channelId },
    })
  }
  const channel =
    target.scope === 'channel' ? draft.channels[target.channelId] : undefined
  const user =
    target.scope === 'user'
      ? draft.users[target.userId][target.index]
      : undefined
  const policy = channel ?? user ?? draft.model
  const model = channel?.upstream_model ?? draft.model.model
  const isPassThrough =
    target.scope === 'channel' &&
    !!props.sources.pass_through?.[target.channelId]
  const fixed =
    target.scope === 'channel' && !!props.sources.fixed_body?.[target.channelId]
  const hints = policyHints(policy, model).filter((hint) =>
    channel ? hint.kind !== 'required' : hint.kind === 'required'
  )
  return (
    <div className='space-y-4'>
      <div className='flex flex-wrap items-end gap-2'>
        <Field className='min-w-0 flex-1 basis-60'>
          <FieldLabel htmlFor='draft-scope'>{t('Scope')}</FieldLabel>
          <Combobox
            id='draft-scope'
            aria-label={t('Scope')}
            options={targets.map((item) => ({
              value: JSON.stringify(item.target),
              label: item.label,
            }))}
            value={JSON.stringify(target)}
            onValueChange={(value) => {
              const selected = targets.find(
                (item) => JSON.stringify(item.target) === value
              )
              if (selected) {
                setTarget(selected.target)
                setAdding(false)
              }
            }}
          />
        </Field>
        {!!props.groups.length && (
          <Button
            type='button'
            variant='outline'
            onClick={() => setAdding(!adding)}
            aria-expanded={adding}
          >
            {t('Add user rule')}
          </Button>
        )}
      </div>
      {adding && (
        <AddUserPolicy
          draft={draft}
          groups={props.groups}
          onAdd={(userId, policy) => {
            const existing = draft.users?.[userId] ?? []
            props.onChange({
              ...draft,
              users: { ...draft.users, [userId]: [...existing, policy] },
            })
            setTarget({ scope: 'user', userId, index: existing.length })
            setAdding(false)
          }}
        />
      )}
      <p className='text-muted-foreground text-sm'>
        {channel
          ? t(
              'Selection checks the normalized request. Final validation checks the outgoing request after channel overrides.'
            )
          : t(
              'Admission checks the original request before model and user overrides.'
            )}
      </p>
      {target.scope === 'channel' &&
        props.sources.cross_protocol?.[target.channelId] && (
          <Alert>
            <AlertDescription>
              {t('Review field names after protocol conversion.')}
            </AlertDescription>
          </Alert>
        )}
      {fixed && (
        <Alert>
          <AlertDescription>
            {t('This plugin requires a fixed request body.')}
          </AlertDescription>
        </Alert>
      )}
      {channel && !fixed && (
        <Field orientation='horizontal'>
          <Checkbox
            id='draft-pass-through'
            checked={!!channel?.normalized_pass_through}
            onCheckedChange={(checked) =>
              props.onChange(
                updateDraft(draft, target, {
                  normalized_pass_through: checked === true,
                })
              )
            }
          />
          <FieldLabel htmlFor='draft-pass-through'>
            {t(
              'Pass through the normalized body instead of the original bytes'
            )}
          </FieldLabel>
        </Field>
      )}
      {(isPassThrough || channel?.normalized_pass_through) && (
        <Alert>
          <AlertDescription>
            {t(
              'Channel rewrites cannot run in pass-through mode. Original bytes also exclude public rewrites.'
            )}
          </AlertDescription>
        </Alert>
      )}
      {(['parameter_capabilities', 'param_override'] as const).map((name) => {
        const capabilities = name === 'parameter_capabilities'
        const label = capabilities
          ? t('Configure capabilities')
          : t('Configure parameter overrides')
        const open = () =>
          setEditor(capabilities ? 'capabilities' : 'overrides')
        // The review displays redacted data. The editor always receives the original draft.
        const text = capabilities
          ? policyPreview(policy.parameter_capabilities ?? {})
          : JSON.stringify(
              JSON.parse(
                policyPreview({ param_override: policy.param_override ?? {} })
              ).param_override,
              null,
              2
            )
        return (
          <div className='min-w-0 space-y-2' key={name}>
            <Button type='button' size='sm' variant='outline' onClick={open}>
              {label}
            </Button>
            <ParameterOverview
              name={name}
              value={text}
              label={label}
              policyScope={target.scope}
              onInspect={open}
            >
              <pre className='bg-muted overflow-auto rounded-md p-3 text-xs break-all whitespace-pre-wrap'>
                {text}
              </pre>
            </ParameterOverview>
          </div>
        )
      })}
      {hints.length > 0 && (
        <Alert>
          <AlertDescription>
            <ul className='list-disc pl-4'>
              {hints.map((hint) => {
                let message = t(
                  'The override may violate the channel constraint.'
                )
                if (hint.kind === 'selection') {
                  message = t(
                    'Channel selection still runs before this rewrite.'
                  )
                }
                if (hint.kind === 'required') {
                  message = t(
                    'A default cannot supply a required input before admission.'
                  )
                }
                return (
                  <li key={`${hint.path}/${hint.kind}`}>
                    <code>{hint.path}</code> · {message}
                  </li>
                )
              })}
            </ul>
          </AlertDescription>
        </Alert>
      )}
      {user && (
        <StaticDataTable
          tableProps={{ 'aria-label': t('Public admission') }}
          data={compareAdmission(draft, user)}
          getRowKey={(entry) => entry.path}
          emptyContent={t('Not configured')}
          columns={[
            {
              id: 'parameter',
              header: t('Parameter'),
              cell: (entry) => (
                <code title={entry.path}>{capabilityLabel(entry.path, t)}</code>
              ),
            },
            {
              id: 'model',
              header: t('Model default'),
              cell: (entry) => (
                <code className='break-all whitespace-normal'>
                  {JSON.stringify(entry.original) ?? '—'}
                </code>
              ),
            },
            {
              id: 'effective',
              header: t('Public admission'),
              cell: (entry) => (
                <code className='break-all whitespace-normal'>
                  {JSON.stringify(entry.effective)}
                </code>
              ),
            },
            {
              id: 'removed',
              header: t('Removed constraints'),
              cell: (entry) => (
                <span className='break-all whitespace-normal'>
                  {entry.removed.join(', ') || '—'}
                </span>
              ),
            },
          ]}
        />
      )}
      {editor === 'capabilities' && (
        <ParameterCapabilityEditorDialog
          open
          policyScope={target.scope}
          modelScope={!channel}
          userScope={!!user}
          value={JSON.stringify(policy.parameter_capabilities ?? {})}
          models={[model]}
          paramOverrideConfigured={
            !!Object.keys(policy.param_override ?? {}).length
          }
          onOpenChange={(open) => {
            if (!open) setEditor(null)
          }}
          onSave={(value) =>
            props.onChange(
              updateDraft(draft, target, {
                parameter_capabilities: JSON.parse(value || '{}'),
              })
            )
          }
        />
      )}
      {editor === 'overrides' && (
        <ParamOverrideEditorDialog
          open
          policyScope={target.scope}
          value={
            Object.keys(policy.param_override ?? {}).length
              ? JSON.stringify(policy.param_override)
              : ''
          }
          onOpenChange={(open) => {
            if (!open) setEditor(null)
          }}
          onSave={(value) =>
            props.onChange(
              updateDraft(draft, target, {
                param_override: JSON.parse(value || '{}'),
              })
            )
          }
        />
      )}
    </div>
  )
}

function AddUserPolicy(props: {
  draft: ParameterPolicyRelease
  groups: string[]
  onAdd: (userId: string, policy: UserBodyPolicy) => void
}) {
  const { t } = useTranslation()
  const [id, setId] = useState(
    props.draft.user_id ? String(props.draft.user_id) : ''
  )
  const [group, setGroup] = useState(props.groups[0])
  const exists = props.draft.users?.[id]?.some(
    (policy) =>
      policy.routing_group === group && policy.model === props.draft.model.model
  )
  const valid = /^[1-9]\d*$/.test(id) && Number.isSafeInteger(Number(id))
  return (
    <div className='grid items-end gap-3 rounded-md border p-3 sm:grid-cols-[1fr_1fr_auto]'>
      <Field>
        <FieldLabel htmlFor='new-policy-user'>{t('User ID')}</FieldLabel>
        <Input
          type='number'
          min={1}
          id='new-policy-user'
          value={id}
          readOnly={!!props.draft.user_id}
          aria-invalid={!!id && !valid}
          onChange={(event) => setId(event.target.value)}
        />
      </Field>
      <Field>
        <FieldLabel htmlFor='new-policy-group'>{t('API group')}</FieldLabel>
        <Combobox
          id='new-policy-group'
          aria-label={t('API group')}
          value={group}
          options={props.groups.map((value) => ({ value, label: value }))}
          onValueChange={(value) => {
            if (value) setGroup(value)
          }}
        />
      </Field>
      <Button
        type='button'
        disabled={!valid || exists || !group}
        onClick={() =>
          props.onAdd(id, {
            model: props.draft.model.model,
            policy_version: 2,
            routing_group: group,
            revision: '',
          })
        }
      >
        {exists ? t('Configured') : t('Add')}
      </Button>
    </div>
  )
}
