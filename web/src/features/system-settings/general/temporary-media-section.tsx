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
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { FieldGroup } from '@/components/ui/field'
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'

import { SettingsForm } from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useResetForm } from '../hooks/use-reset-form'
import { useUpdateOption } from '../hooks/use-update-option'

// The option stores whole decimal MB. The local converter caps decoded
// videos at 200 MiB, so only values up to 209 MB can lower that limit.
const maxCustomVideoMB = Math.floor((200 * 1024 * 1024) / 1_000_000)
const defaultVideoOptionMB = 1024

export function TemporaryMediaSection(props: {
  videoMaxMB?: number
  mediaMaxMB?: number
}) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()
  const videoLimitError = t('Enter an integer between {{min}} and {{max}}.', {
    min: 1,
    max: maxCustomVideoMB,
  })
  const schema = z.object({
    videoMaxMB: z
      .number({ error: videoLimitError })
      .int(videoLimitError)
      .min(1, videoLimitError)
      .max(maxCustomVideoMB, videoLimitError)
      .nullable(),
    mediaMaxMB: z.number().int().min(1).max(1_000_000),
  })
  const videoMaxMB = props.videoMaxMB ?? defaultVideoOptionMB
  const defaultValues = {
    videoMaxMB: videoMaxMB > maxCustomVideoMB ? null : videoMaxMB,
    mediaMaxMB: props.mediaMaxMB ?? 2000,
  }
  const form = useForm<z.infer<typeof schema>>({
    resolver: zodResolver(schema),
    defaultValues,
  })
  useResetForm(form, defaultValues)
  const onSave = form.handleSubmit(async (values) => {
    if (values.videoMaxMB !== defaultValues.videoMaxMB) {
      const result = await updateOption.mutateAsync({
        key: 'asset_storage_setting.seedance_video_max_mb',
        value: String(values.videoMaxMB ?? defaultVideoOptionMB),
      })
      if (!result.success) return
    }
    if (values.mediaMaxMB !== defaultValues.mediaMaxMB) {
      const result = await updateOption.mutateAsync({
        key: 'asset_storage_setting.seedance_media_max_mb',
        value: String(values.mediaMaxMB),
      })
      if (!result.success) return
    }
    form.reset(values)
  })

  return (
    <SettingsSection title={t('Temporary media conversion and storage')}>
      <Form {...form}>
        <SettingsForm onSubmit={onSave}>
          <SettingsPageFormActions
            onSave={onSave}
            isSaving={form.formState.isSubmitting}
            isSaveDisabled={!form.formState.isDirty}
          />
          <p className='text-muted-foreground text-sm'>
            {t(
              'Task plugins and video relay share local storage. Providers must be able to reach the gateway’s public media URLs. Video relay can convert up to 64 MiB per request.'
            )}
          </p>
          <FieldGroup>
            <FormField
              control={form.control}
              name='videoMaxMB'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>
                    {t('Base64 video size limit per file (MB)')}
                  </FormLabel>
                  <FormControl>
                    <Input
                      {...field}
                      value={field.value ?? ''}
                      placeholder='200 MiB'
                      type='number'
                      min={1}
                      max={maxCustomVideoMB}
                      step={1}
                      onChange={(event) =>
                        field.onChange(
                          event.target.value === '' &&
                            !event.target.validity.badInput
                            ? null
                            : event.target.valueAsNumber
                        )
                      }
                      disabled={form.formState.isSubmitting}
                    />
                  </FormControl>
                  <FormDescription>
                    {t(
                      'Leave blank to allow up to 200 MiB (about 209.7 MB) per decoded video. Enter 1–209 MB for a lower limit. Providers may impose stricter limits.'
                    )}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='mediaMaxMB'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>
                    {t('Local temporary media storage limit (MB)')}
                  </FormLabel>
                  <FormControl>
                    <Input
                      {...field}
                      type='number'
                      min={1}
                      max={1_000_000}
                      step={1}
                      onChange={(event) =>
                        field.onChange(event.target.valueAsNumber)
                      }
                      disabled={form.formState.isSubmitting}
                    />
                  </FormControl>
                  <FormDescription>
                    {t(
                      'Converted images and videos share this directory (2000 MB by default). When space runs out, the oldest files are deleted first. Files uploaded in the last 15 minutes are protected.'
                    )}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
          </FieldGroup>
        </SettingsForm>
      </Form>
    </SettingsSection>
  )
}
