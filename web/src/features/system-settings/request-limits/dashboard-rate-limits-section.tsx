import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { ErrorState } from '@/components/error-state'
import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'

import {
  SettingsControlGroup,
  SettingsForm,
  SettingsSwitchField,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOption } from '../hooks/use-update-option'

const ruleSchema = z.object({
  enabled: z.boolean(),
  limit: z.number().int().min(1).max(60000),
  window_seconds: z.number().int().min(1).max(1200),
})
const limitsSchema = z.object({
  login: ruleSchema,
  refresh: ruleSchema,
  api: ruleSchema,
  search: ruleSchema,
  log_query: ruleSchema,
  critical_ip: ruleSchema,
  refresh_ip: ruleSchema,
  api_ip: ruleSchema,
})
type Limits = z.infer<typeof limitsSchema>

export function DashboardRateLimitsSection(props: { raw: string }) {
  const { t } = useTranslation()
  let limits: Limits
  try {
    limits = limitsSchema.parse(JSON.parse(props.raw))
  } catch {
    return <ErrorState title={t('Failed to load settings')} />
  }
  return <DashboardRateLimitsForm key={props.raw} initial={limits} />
}

function DashboardRateLimitsForm(props: { initial: Limits }) {
  const { t } = useTranslation()
  const update = useUpdateOption()
  const form = useForm<Limits>({
    defaultValues: props.initial,
    resolver: zodResolver(limitsSchema),
    mode: 'onChange',
  })
  const save = form.handleSubmit((values) => {
    update.mutate(
      { key: 'DashboardRateLimits', value: JSON.stringify(values) },
      {
        onSuccess: () => form.reset(values),
      }
    )
  })
  const groups = [
    {
      title: t('Per-user defaults'),
      description: t(
        'Users with a limit of 0 inherit these counts. The time window applies to everyone, including users with custom limits.'
      ),
      rules: [
        ['login', t('Login rate limit')],
        ['refresh', t('Session refresh rate limit')],
        ['api', t('Dashboard API rate limit')],
        ['search', t('Search rate limit')],
        ['log_query', t('Log query limit')],
      ],
    },
    {
      title: t('Shared IP limits'),
      description: t(
        'These limits apply before per-user limits. Login attempts share the sensitive operation limit. Session refreshes are counted separately.'
      ),
      rules: [
        ['critical_ip', t('Login and sensitive operations')],
        ['refresh_ip', t('Session refreshes per IP')],
        ['api_ip', t('All API requests per IP')],
      ],
    },
  ] as const
  return (
    <SettingsSection title={t('Dashboard rate limits')}>
      <Form {...form}>
        <SettingsForm noValidate onSubmit={save}>
          <SettingsPageFormActions
            onSave={save}
            isSaving={update.isPending}
            isSaveDisabled={!form.formState.isDirty}
            onReset={() => form.reset()}
            isResetDisabled={!form.formState.isDirty}
            saveLabel='Save rate limits'
          />
          {groups.map((group) => (
            <SettingsControlGroup
              key={group.title}
              role='group'
              aria-label={group.title}
              className='space-y-3 p-4'
            >
              <div className='space-y-1'>
                <h4 className='text-sm font-semibold'>{group.title}</h4>
                <p className='text-muted-foreground text-sm'>
                  {group.description}
                </p>
              </div>
              {group.rules.map(([key, label]) => (
                <div
                  key={key}
                  role='group'
                  aria-label={label}
                  className='grid min-w-0 grid-cols-2 items-start gap-3 border-t pt-3 @2xl/settings:grid-cols-[minmax(0,2fr)_minmax(0,1fr)_minmax(0,1fr)]'
                >
                  <FormField
                    control={form.control}
                    name={`${key}.enabled`}
                    render={({ field }) => (
                      <SettingsSwitchField
                        controlId={`limit-${key}`}
                        className='col-span-2 self-center @2xl/settings:col-span-1'
                        label={label}
                        checked={field.value}
                        disabled={
                          update.isPending ||
                          (key === 'critical_ip' &&
                            props.initial.critical_ip.enabled)
                        }
                        onCheckedChange={field.onChange}
                      />
                    )}
                  />
                  {(['limit', 'window_seconds'] as const).map((fieldKey) => (
                    <FormField
                      key={fieldKey}
                      control={form.control}
                      name={`${key}.${fieldKey}`}
                      render={({ field, fieldState }) => (
                        <FormItem className='min-w-0'>
                          <FormLabel>
                            {fieldKey === 'limit'
                              ? t('Requests')
                              : t('Window (seconds)')}
                          </FormLabel>
                          <FormControl>
                            <Input
                              {...field}
                              type='number'
                              min={1}
                              step={1}
                              max={fieldKey === 'limit' ? 60000 : 1200}
                              disabled={update.isPending}
                              value={
                                Number.isFinite(field.value) ? field.value : ''
                              }
                              onChange={(event) =>
                                field.onChange(event.target.valueAsNumber)
                              }
                            />
                          </FormControl>
                          {fieldState.error && (
                            <FormMessage>
                              {fieldKey === 'limit'
                                ? t('Enter a whole number from 1 to 60000')
                                : t('Enter a whole number from 1 to 1200')}
                            </FormMessage>
                          )}
                        </FormItem>
                      )}
                    />
                  ))}
                </div>
              ))}
            </SettingsControlGroup>
          ))}
        </SettingsForm>
      </Form>
    </SettingsSection>
  )
}
