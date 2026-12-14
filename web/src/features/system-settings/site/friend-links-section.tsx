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
import { useRef, useState } from 'react'
import { useFieldArray, useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { EmptyState } from '@/components/empty-state'
import {
  ArrowDown,
  ArrowUp,
  Link2,
  Plus,
  Trash2,
  Upload,
} from '@/components/icons'
import { FriendIcon } from '@/components/layout/components/friend-links'
import { Button } from '@/components/ui/button'
import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { useDebounce } from '@/hooks/use-debounce'
import { formatNumber } from '@/lib/format'
import {
  friendLinkForm,
  isUploadedIcon,
  MAX_FRIEND_ICON_BYTES,
  MAX_FRIEND_LINKS,
  validIconSource,
  type FriendLink,
} from '@/lib/friend-links'

import {
  SettingsControlGroup,
  SettingsForm,
  SettingsFormGrid,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOption } from '../hooks/use-update-option'

function IconInput(props: {
  value: string
  onChange: (value: string) => void
  onBlur: () => void
  inputRef: (element: HTMLInputElement | null) => void
  onReading: (reading: boolean) => void
}) {
  const { t } = useTranslation()
  const picker = useRef<HTMLInputElement>(null)
  const preview = useDebounce(props.value.trim(), 350)
  const uploaded = isUploadedIcon(props.value)
  const imageHelp = t(
    'Use PNG, JPEG or WebP up to 256 KB and 1024 × 1024 pixels.'
  )

  function upload(file: File) {
    if (
      !['image/png', 'image/jpeg', 'image/webp'].includes(file.type) ||
      !file.size ||
      file.size > MAX_FRIEND_ICON_BYTES
    ) {
      toast.error(imageHelp)
      return
    }
    props.onReading(true)
    const reader = new FileReader()
    reader.addEventListener('load', async () => {
      const image = new Image()
      image.src = String(reader.result)
      try {
        await image.decode()
        if (image.naturalWidth > 1024 || image.naturalHeight > 1024) {
          toast.error(imageHelp)
        } else {
          props.onChange(image.src)
        }
      } catch {
        toast.error(imageHelp)
      } finally {
        props.onReading(false)
      }
    })
    reader.addEventListener('error', () => {
      toast.error(imageHelp)
      props.onReading(false)
    })
    reader.readAsDataURL(file)
  }

  return (
    <FormItem className='col-span-full'>
      <FormLabel>{t('Link icon')}</FormLabel>
      <div className='flex items-center gap-2'>
        <FriendIcon src={validIconSource(preview) ? preview : ''} />
        <FormControl>
          <Input
            ref={props.inputRef}
            inputMode='url'
            value={uploaded ? '' : props.value}
            placeholder={
              uploaded
                ? t('Icon uploaded. Enter a URL to replace it.')
                : 'https://example.com/icon.png'
            }
            onBlur={props.onBlur}
            onChange={(event) => props.onChange(event.target.value)}
          />
        </FormControl>
        <Input
          ref={picker}
          type='file'
          hidden
          accept='image/png,image/jpeg,image/webp'
          onChange={(event) => {
            const file = event.target.files?.[0]
            event.target.value = ''
            if (file) upload(file)
          }}
        />
        <Button
          type='button'
          variant='outline'
          onClick={() => picker.current?.click()}
        >
          <Upload />
          {t('Upload')}
        </Button>
      </div>
      <FormMessage />
    </FormItem>
  )
}

export function FriendLinksSection(props: { links: FriendLink[] }) {
  const { t } = useTranslation()
  const update = useUpdateOption()
  const [reading, setReading] = useState(false)
  const [deleting, setDeleting] = useState<number | null>(null)
  const form = useForm({
    resolver: zodResolver(friendLinkForm),
    values: { links: props.links },
  })
  const links = useFieldArray({ control: form.control, name: 'links' })
  const busy = reading || update.isPending
  const save = form.handleSubmit((values) => {
    if (busy || !form.formState.isDirty) return
    update.mutate(
      { key: 'FriendLinks', value: JSON.stringify(values.links) },
      {
        onSuccess: () => form.reset(values),
      }
    )
  })

  return (
    <SettingsSection title={t('Friend links')}>
      <Form {...form}>
        <SettingsForm onSubmit={save}>
          <SettingsPageFormActions
            onSave={save}
            onReset={() => form.reset()}
            isSaving={update.isPending}
            isSaveDisabled={busy || !form.formState.isDirty}
            isResetDisabled={busy || !form.formState.isDirty}
          />
          <div className='flex flex-wrap items-center justify-between gap-3'>
            <div className='text-muted-foreground space-y-1 text-sm'>
              <p>
                {t(
                  'Add up to 12 links to the header. Extra links appear in a menu.'
                )}
              </p>
              <p>
                {t(
                  'Use PNG, JPEG or WebP up to 256 KB and 1024 × 1024 pixels.'
                )}
              </p>
            </div>
            <Button
              type='button'
              variant='outline'
              disabled={busy || links.fields.length >= MAX_FRIEND_LINKS}
              onClick={() =>
                links.append({ tooltip: '', url: '', icon_url: '' })
              }
            >
              <Plus />
              {t('Add friend link')}
            </Button>
          </div>
          {!links.fields.length && (
            <EmptyState
              icon={Link2}
              title={t('No friend links yet')}
              className='min-h-44'
            />
          )}
          {links.fields.map((item, index) => (
            <SettingsControlGroup key={item.id}>
              <fieldset disabled={busy} className='min-w-0 space-y-3'>
                <div className='flex items-center gap-1'>
                  <span className='me-auto text-sm font-medium'>
                    {t('Friend link {{number}}', {
                      number: formatNumber(index + 1),
                    })}
                  </span>
                  <Button
                    type='button'
                    size='icon'
                    variant='ghost'
                    aria-label={t('Move up')}
                    disabled={busy || !index}
                    onClick={() => links.move(index, index - 1)}
                  >
                    <ArrowUp />
                  </Button>
                  <Button
                    type='button'
                    size='icon'
                    variant='ghost'
                    aria-label={t('Move down')}
                    disabled={busy || index === links.fields.length - 1}
                    onClick={() => links.move(index, index + 1)}
                  >
                    <ArrowDown />
                  </Button>
                  <Button
                    type='button'
                    size='icon'
                    variant='destructive'
                    aria-label={t('Remove friend link')}
                    onClick={() => setDeleting(index)}
                  >
                    <Trash2 />
                  </Button>
                </div>
                <SettingsFormGrid>
                  <FormField
                    control={form.control}
                    name={`links.${index}.tooltip`}
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Tooltip text')}</FormLabel>
                        <FormControl>
                          <Input {...field} />
                        </FormControl>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                  <FormField
                    control={form.control}
                    name={`links.${index}.url`}
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Link URL')}</FormLabel>
                        <FormControl>
                          <Input
                            {...field}
                            inputMode='url'
                            placeholder='https://example.com'
                          />
                        </FormControl>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                  <FormField
                    control={form.control}
                    name={`links.${index}.icon_url`}
                    render={({ field }) => (
                      <IconInput
                        inputRef={field.ref}
                        value={field.value}
                        onBlur={field.onBlur}
                        onChange={field.onChange}
                        onReading={setReading}
                      />
                    )}
                  />
                </SettingsFormGrid>
              </fieldset>
            </SettingsControlGroup>
          ))}
        </SettingsForm>
      </Form>
      <ConfirmDialog
        open={deleting !== null}
        onOpenChange={(open) => {
          if (!open) setDeleting(null)
        }}
        title={t('Remove friend link')}
        desc={t('The link will disappear from the header when you save.')}
        confirmText={t('Remove')}
        destructive
        handleConfirm={() => {
          if (deleting !== null) links.remove(deleting)
          setDeleting(null)
        }}
      />
    </SettingsSection>
  )
}
