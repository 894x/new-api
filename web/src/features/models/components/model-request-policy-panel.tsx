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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'

import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Form } from '@/components/ui/form'
import type { ParameterField } from '@/features/channels/components/dialogs/parameter-editor'
import { channelFormSchema } from '@/features/channels/lib/channel-form'
import {
  parseParameterCapabilityConfigStrict,
  validateParameterCapabilityConfig,
} from '@/features/channels/lib/parameter-capabilities'
import {
  createServerError,
  getServerErrorMessage,
  requireServerSuccess,
} from '@/lib/server-error-message'

import {
  getModelRequestPolicy,
  saveModelRequestPolicy,
  type ModelRequestPolicy,
} from '../api'
import { modelsQueryKeys } from '../lib/query-keys'
import { ParameterSettings } from './parameter-settings'

export function ModelRequestPolicyPanel(props: {
  modelName: string
  onDirtyChange: (dirty: boolean) => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const query = useQuery({
    queryKey: [...modelsQueryKeys.all, 'request-policy', props.modelName],
    queryFn: async () => {
      const response = requireServerSuccess(
        await getModelRequestPolicy(props.modelName)
      )
      if (!response.data) {
        throw createServerError(response, t('Failed to load model'))
      }
      return response.data
    },
  })
  if (query.isPending) return <LoadingState />
  if (query.isError) {
    return (
      <ErrorState
        description={query.error.message}
        onRetry={() => void query.refetch()}
      />
    )
  }
  return (
    <RequestPolicyEditor
      key={props.modelName}
      policy={query.data}
      modelName={props.modelName}
      onDirtyChange={props.onDirtyChange}
      onSave={async (policy) => {
        requireServerSuccess(await saveModelRequestPolicy(policy))
        await queryClient.invalidateQueries({ queryKey: modelsQueryKeys.all })
      }}
    />
  )
}

function policySchema(userScope: boolean) {
  return z.object({
    parameter_capabilities:
      channelFormSchema.shape.parameter_capabilities.superRefine(
        (text, ctx) => {
          const parsed = parseParameterCapabilityConfigStrict(text ?? '')
          if (!parsed.success) {
            if (parsed.error === 'invalid_schema') {
              ctx.addIssue({
                code: 'custom',
                message:
                  'Parameter capability JSON does not match the expected structure.',
              })
            }
            return
          }
          if (
            validateParameterCapabilityConfig(parsed.config, userScope).length
          ) {
            ctx.addIssue({
              code: 'custom',
              message: 'Fix parameter capability errors before saving.',
            })
          }
        }
      ),
    param_override: channelFormSchema.shape.param_override,
    header_override: channelFormSchema.shape.header_override,
    response_header_override: channelFormSchema.shape.response_header_override,
    response_body_override: channelFormSchema.shape.response_body_override,
  })
}
type PolicyValues = z.infer<ReturnType<typeof policySchema>>

export function RequestPolicyEditor(props: {
  policy: ModelRequestPolicy
  modelName: string
  userScope?: { userId: number; group: string }
  readOnly?: boolean
  onDirtyChange: (dirty: boolean) => void
  onSavingChange?: (saving: boolean) => void
  onSave: (policy: ModelRequestPolicy) => Promise<void>
}) {
  const { t } = useTranslation()
  const form = useForm<PolicyValues>({
    resolver: zodResolver(policySchema(!!props.userScope)),
    defaultValues: {
      parameter_capabilities: JSON.stringify(
        props.policy.parameter_capabilities ?? {},
        null,
        2
      ),
      param_override: JSON.stringify(
        props.policy.param_override ?? {},
        null,
        2
      ),
      header_override:
        JSON.stringify(props.policy.header_override, null, 2) ?? '',
      response_header_override:
        JSON.stringify(props.policy.response_header_override, null, 2) ?? '',
      response_body_override:
        JSON.stringify(props.policy.response_body_override, null, 2) ?? '',
    },
  })
  const [draftDirty, setDraftDirty] = useState(false)
  const [releaseView, setReleaseView] = useState<'base' | 'body' | 'static'>(
    'base'
  )
  const [invalidField, setInvalidField] = useState<ParameterField>()
  const dirty = form.formState.isDirty || draftDirty
  const onDirtyChange = props.onDirtyChange
  useEffect(() => onDirtyChange(dirty), [dirty, onDirtyChange])

  const save = useMutation({
    meta: { errorToast: false },
    mutationFn: async (values: PolicyValues) => {
      if (props.readOnly) {
        throw new Error(t('No permission to perform this action'))
      }
      await props.onSave({
        ...(props.policy.policy_version === 1 && { policy_version: 1 }),
        model: props.modelName,
        parameter_capabilities: JSON.parse(
          values.parameter_capabilities?.trim() || '{}'
        ),
        param_override: JSON.parse(values.param_override?.trim() || '{}'),
        header_override: JSON.parse(values.header_override?.trim() || '{}'),
        response_header_override: JSON.parse(
          values.response_header_override?.trim() || '{}'
        ),
        response_body_override: JSON.parse(
          values.response_body_override?.trim() || '{}'
        ),
      })
    },
    onSuccess: (_, values) => {
      form.reset(values)
      props.onDirtyChange(false)
      toast.success(t('Saved successfully'))
    },
  })
  const onSavingChange = props.onSavingChange
  useEffect(
    () => onSavingChange?.(save.isPending),
    [onSavingChange, save.isPending]
  )
  const disabled = save.isPending || props.readOnly

  return (
    <Form {...form}>
      <div
        className={
          props.userScope
            ? 'flex min-w-0 flex-col gap-4'
            : 'flex min-h-0 flex-1 flex-col gap-3 overflow-auto px-4 pb-4 [&>*]:shrink-0'
        }
      >
        <ParameterSettings
          modelName={props.modelName}
          userScope={props.userScope}
          readOnly={props.readOnly}
          disabled={save.isPending}
          invalidField={invalidField}
          onDraftChange={setDraftDirty}
          onReleaseView={setReleaseView}
        />
        {save.isError && (
          <Alert variant='destructive'>
            <AlertDescription>
              {getServerErrorMessage(save.error, t('Operation failed'))}
            </AlertDescription>
          </Alert>
        )}
        {!draftDirty && (releaseView !== 'body' || dirty) && (
          <div className='flex flex-wrap justify-end gap-2'>
            {releaseView === 'base' && (
              <Button
                type='button'
                variant='outline'
                disabled={disabled}
                onClick={() => {
                  form.setValue('parameter_capabilities', '{}', {
                    shouldDirty: true,
                  })
                  form.setValue('param_override', '{}', { shouldDirty: true })
                  form.setValue('header_override', '', { shouldDirty: true })
                  form.setValue('response_header_override', '', {
                    shouldDirty: true,
                  })
                  form.setValue('response_body_override', '', {
                    shouldDirty: true,
                  })
                  form.clearErrors()
                }}
              >
                {t('Clear all')}
              </Button>
            )}
            <Button
              type='button'
              disabled={!dirty || disabled}
              onClick={() => {
                setInvalidField(undefined)
                void form.handleSubmit(
                  (values) => save.mutate(values),
                  (errors) =>
                    setInvalidField(Object.keys(errors)[0] as ParameterField)
                )()
              }}
            >
              {save.isPending ? t('Saving...') : t('Save')}
            </Button>
          </div>
        )}
      </div>
    </Form>
  )
}
