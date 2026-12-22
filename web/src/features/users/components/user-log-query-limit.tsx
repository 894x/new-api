import { useEffect, useState } from 'react'
import { useFormContext } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { SideDrawerSection } from '@/components/drawer-layout'
import {
  Accordion,
  AccordionContent,
  AccordionItem,
  AccordionTrigger,
} from '@/components/ui/accordion'
import { Button } from '@/components/ui/button'
import {
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'

import type { UserFormValues } from '../lib/user-form'

type LimitKey = keyof NonNullable<UserFormValues['dashboard_rate_limits']>

function RateLimitField(props: {
  name: 'log_query_rate_limit' | `dashboard_rate_limits.${LimitKey}`
  label: string
  policy: UserFormValues['log_query_rate_limit_policy']
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n?.resolvedLanguage || i18n?.language)
  const form = useFormContext<UserFormValues>()
  const policy = props.policy
  const logQuery = props.name === 'log_query_rate_limit'
  return (
    <FormField
      control={form.control}
      name={props.name}
      render={({ field, fieldState }) => (
        <FormItem>
          <FormLabel>{props.label}</FormLabel>
          <div className='flex flex-wrap gap-2'>
            <FormControl>
              <Input
                {...field}
                className='min-w-24 flex-1'
                type='number'
                min={0}
                max={policy?.max_limit ?? 60000}
                step={1}
                disabled={!policy}
                value={field.value ?? 0}
                onChange={(event) =>
                  field.onChange(
                    event.target.value === '' ? 0 : Number(event.target.value)
                  )
                }
              />
            </FormControl>
            <Button
              type='button'
              variant='outline'
              className='h-auto max-w-full whitespace-normal'
              aria-label={
                logQuery
                  ? undefined
                  : t('Use global default for {{label}}', {
                      label: props.label,
                    })
              }
              disabled={!policy}
              onClick={() => field.onChange(0)}
            >
              {t('Use global default')}
            </Button>
          </div>

          {policy && (
            <FormDescription>
              {t('Global default: {{limit}} requests / {{seconds}} seconds', {
                limit: formatNumber(policy.default_limit, locale),
                seconds: formatNumber(policy.window_seconds, locale),
              })}
              {!policy.enabled && (
                <span className='block'>
                  {logQuery
                    ? t(
                        'Log query limiting is disabled globally; saved overrides will apply when enabled.'
                      )
                    : t('Disabled globally')}
                </span>
              )}
              {logQuery && (
                <span className='block'>
                  {t(
                    '0 inherits the global default. Token log queries share this limit across all API keys of this user. Global IP limits still apply.'
                  )}
                </span>
              )}
            </FormDescription>
          )}
          {fieldState.error && (
            <FormMessage>
              {t('Enter a whole number from 0 to 60000')}
            </FormMessage>
          )}
        </FormItem>
      )}
    />
  )
}

export function UserLogQueryLimit() {
  const { t } = useTranslation()
  const form = useFormContext<UserFormValues>()
  const policies = form.watch('dashboard_rate_limit_policies')
  const [expanded, setExpanded] = useState<string[]>([])
  const { errors, submitCount } = form.formState
  const hasError = !!(
    errors.dashboard_rate_limits || errors.log_query_rate_limit
  )
  useEffect(() => {
    if (hasError) setExpanded(['limits'])
  }, [hasError, submitCount])

  const fields = [
    ['login', t('Login rate limit')],
    ['refresh', t('Session refresh rate limit')],
    ['api', t('Dashboard API rate limit')],
    ['search', t('Search rate limit')],
  ] as const

  return (
    <Accordion value={expanded} onValueChange={setExpanded}>
      <AccordionItem
        value='limits'
        className='rounded-xl bg-[var(--console-surface-subtle)] px-3'
      >
        <AccordionTrigger className='items-center font-semibold hover:no-underline'>
          {t('Rate limits')}
        </AccordionTrigger>
        <AccordionContent>
          <SideDrawerSection>
            {policies && (
              <>
                <p className='text-muted-foreground text-sm'>
                  {t(
                    'Set requests per user. Enter 0 to use the global default. IP limits still apply.'
                  )}
                </p>
                {fields.map(([key, label]) => (
                  <RateLimitField
                    key={key}
                    name={`dashboard_rate_limits.${key}`}
                    label={label}
                    policy={policies[key]}
                  />
                ))}
              </>
            )}
            <RateLimitField
              name='log_query_rate_limit'
              label={t('Log query limit')}
              policy={form.watch('log_query_rate_limit_policy')}
            />
          </SideDrawerSection>
        </AccordionContent>
      </AccordionItem>
    </Accordion>
  )
}
