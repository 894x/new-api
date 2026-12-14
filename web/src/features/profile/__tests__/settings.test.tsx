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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { updateUserSettings } from '../api'
import { ProfileHeader } from '../components/profile-header'
import { NotificationTab } from '../components/tabs/notification-tab'
import { Profile } from '../index'
import type { UserProfile } from '../types'

const profile: UserProfile = {
  id: 1,
  username: 'alice',
  display_name: 'Alice',
  role: 1,
  group: 'default',
  quota: 1000000,
  used_quota: 0,
  request_count: 0,
  status: 1,
  aff_count: 0,
  aff_quota: 0,
  aff_history_quota: 0,
  created_time: 0,
}
const settings = {
  notify_type: 'webhook',
  quota_warning_threshold: 1200,
  notification_email: '',
  webhook_url: 'https://example.com/notify',
  webhook_secret: 'webhook-secret',
  bark_url: '',
  gotify_url: '',
  gotify_token: '',
  gotify_priority: 5,
  accept_unset_model_ratio_model: true,
  record_ip_log: true,
  upstream_model_update_notify_enabled: true,
}

afterEach(() => vi.restoreAllMocks())

describe('profile layout', () => {
  it.each([true, false])(
    'keeps language in the second column with sidebar editing enabled=%s',
    async (enabled) => {
      const client = new QueryClient()
      client.setQueryData(['status'], { checkin_enabled: false })
      const user = { ...profile, permissions: { sidebar_settings: enabled } }
      useAuthStore.getState().auth.setUser(user)
      vi.spyOn(api, 'get').mockResolvedValue({
        data: { success: true, data: user },
      })
      try {
        render(
          <QueryClientProvider client={client}>
            <Profile />
          </QueryClientProvider>
        )
        const save = await screen.findByRole('button', {
          name: 'Save Settings',
        })
        const language = screen.getByRole('combobox', {
          name: 'Interface Language',
        })
        const panels = save.closest('.grid')
        expect(panels).toHaveClass(
          '@5xl/content:grid-cols-[minmax(0,1fr)_minmax(22.5rem,0.46fr)]'
        )
        expect(panels).toContainElement(language)
        expect(language.closest('[data-slot="card-content"]')).toHaveClass(
          'pt-2'
        )
        const chat = screen.queryByRole('switch', { name: 'Chat Area' })
        if (enabled) {
          expect(chat).toBeVisible()
          expect(panels).not.toContainElement(chat)
          expect(
            screen.getByRole('switch', { name: 'Playground' }).closest('.grid')
          ).toHaveClass(
            'grid-cols-1',
            '@2xl/content:grid-cols-2',
            '@4xl/content:grid-cols-3'
          )
        } else {
          expect(chat).not.toBeInTheDocument()
        }
      } finally {
        cleanup()
        client.clear()
        useAuthStore.getState().auth.setUser(null)
      }
    }
  )

  it('uses the same responsive summary grid during loading and for long display names', () => {
    const { container, rerender } = render(
      <ProfileHeader profile={null} loading />
    )
    const grid = () => container.querySelector('[data-slot="card-content"]')
    expect(grid()).toHaveClass('grid-cols-1', '@4xl/content:grid-cols-2')
    const name =
      'A very long account display name that needs to stay inside its column'
    rerender(
      <ProfileHeader
        profile={{ ...profile, display_name: name }}
        loading={false}
      />
    )
    expect(grid()).toHaveClass('grid-cols-1', '@4xl/content:grid-cols-2')
    expect(screen.getByRole('heading', { name })).toHaveClass('truncate')
    expect(screen.getAllByRole('term')).toHaveLength(3)
  })

  it('keeps the threshold beside the delivery fields when space permits and stacks them on narrow cards', () => {
    render(<NotificationTab profile={profile} onUpdate={vi.fn()} />)
    const threshold = screen.getByRole('spinbutton', {
      name: 'Quota Warning Threshold',
    })
    const fields = threshold.closest('.grid')
    expect(fields).toHaveClass('grid-cols-1', '@lg:grid-cols-2')
    expect(fields).toContainElement(screen.getByLabelText('Notification Email'))
    const gotify = screen.getByRole('button', { name: 'Gotify' })
    fireEvent.click(gotify)
    expect(gotify).toHaveAttribute('aria-pressed', 'true')
    expect(fields).toContainElement(screen.getByLabelText('Gotify Server URL'))
    expect(fields).toContainElement(screen.getByLabelText('Message Priority'))
    expect(
      screen.queryByLabelText('Notification Email')
    ).not.toBeInTheDocument()
  })
})

describe('user settings saves across profile and security', () => {
  it('disabling IP recording sends the latest complete notification settings', async () => {
    const get = vi.spyOn(api, 'get').mockResolvedValue({
      data: {
        success: true,
        data: { ...profile, setting: JSON.stringify(settings) },
      },
    })
    const put = vi
      .spyOn(api, 'put')
      .mockResolvedValue({ data: { success: true } })
    await updateUserSettings({ record_ip_log: false })
    expect(get).toHaveBeenCalledWith('/api/user/self')
    expect(put).toHaveBeenCalledWith('/api/user/setting', {
      ...settings,
      record_ip_log: false,
    })
  })

  it('saving IP recording for a user with no settings supplies the existing defaults', async () => {
    vi.spyOn(api, 'get').mockResolvedValue({
      data: { success: true, data: profile },
    })
    const put = vi
      .spyOn(api, 'put')
      .mockResolvedValue({ data: { success: true } })
    await updateUserSettings({ record_ip_log: true })
    expect(put).toHaveBeenCalledWith('/api/user/setting', {
      notify_type: 'email',
      quota_warning_threshold: 500000,
      notification_email: '',
      webhook_url: '',
      webhook_secret: '',
      bark_url: '',
      gotify_url: '',
      gotify_token: '',
      gotify_priority: 5,
      accept_unset_model_ratio_model: false,
      record_ip_log: true,
      upstream_model_update_notify_enabled: false,
    })
  })

  it('alternating notification and IP saves retains the latest values from each page', async () => {
    let saved = { ...settings }
    vi.spyOn(api, 'get').mockImplementation(async () => ({
      data: {
        success: true,
        data: { ...profile, setting: JSON.stringify(saved) },
      },
    }))
    vi.spyOn(api, 'put').mockImplementation(async (_url, body) => {
      saved = body as typeof settings
      return { data: { success: true } }
    })
    await updateUserSettings({ record_ip_log: false })
    await updateUserSettings({ quota_warning_threshold: 2500 })
    await updateUserSettings({ record_ip_log: true })
    expect(saved).toEqual({
      ...settings,
      quota_warning_threshold: 2500,
      record_ip_log: true,
    })
  })

  it('a rejected profile read prevents the settings write', async () => {
    vi.spyOn(api, 'get').mockRejectedValue(new Error('offline'))
    const put = vi.spyOn(api, 'put')
    await expect(updateUserSettings({ record_ip_log: false })).rejects.toThrow(
      'offline'
    )
    expect(put).not.toHaveBeenCalled()
  })

  it('an unsuccessful profile response prevents the settings write', async () => {
    vi.spyOn(api, 'get').mockResolvedValue({
      data: { success: false, message: 'Unavailable' },
    })
    const put = vi.spyOn(api, 'put')
    expect(await updateUserSettings({ record_ip_log: false })).toEqual({
      success: false,
      message: 'Unavailable',
    })
    expect(put).not.toHaveBeenCalled()
  })

  it('an unsuccessful settings write is returned to the caller', async () => {
    vi.spyOn(api, 'get').mockResolvedValue({
      data: { success: true, data: profile },
    })
    vi.spyOn(api, 'put').mockResolvedValue({
      data: { success: false, message: 'Save failed' },
    })
    expect(await updateUserSettings({ record_ip_log: true })).toEqual({
      success: false,
      message: 'Save failed',
    })
  })

  it('keeps the streaming usage controls out of customer preferences', async () => {
    const onUpdate = vi.fn()
    const savedProfile = {
      ...profile,
      setting: JSON.stringify({
        ...settings,
        merge_stream_usage_with_finish_reason: true,
        stream_usage_in_first_choice: true,
      }),
    }
    vi.spyOn(api, 'get').mockResolvedValue({
      data: { success: true, data: savedProfile },
    })
    const put = vi
      .spyOn(api, 'put')
      .mockResolvedValue({ data: { success: true } })
    render(<NotificationTab profile={savedProfile} onUpdate={onUpdate} />)

    expect(
      screen.queryByRole('switch', { name: 'Include usage with finish reason' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('switch', {
        name: 'Put usage inside the first choice',
      })
    ).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Save Settings' }))
    await waitFor(() => expect(onUpdate).toHaveBeenCalled())
    expect(put).toHaveBeenCalledWith('/api/user/setting', settings)
  })

  it('saving a stale notification form keeps the current IP setting and the notification edits', async () => {
    const onUpdate = vi.fn()
    vi.spyOn(api, 'get').mockResolvedValue({
      data: {
        success: true,
        data: {
          ...profile,
          setting: JSON.stringify({ ...settings, record_ip_log: false }),
        },
      },
    })
    const put = vi
      .spyOn(api, 'put')
      .mockResolvedValue({ data: { success: true } })
    render(
      <NotificationTab
        profile={{ ...profile, setting: JSON.stringify(settings) }}
        onUpdate={onUpdate}
      />
    )
    expect(
      screen.queryByRole('switch', { name: 'Record IP Address' })
    ).not.toBeInTheDocument()
    fireEvent.change(
      screen.getByRole('spinbutton', { name: 'Quota Warning Threshold' }),
      { target: { value: '2700' } }
    )
    fireEvent.click(screen.getByRole('button', { name: 'Save Settings' }))
    await waitFor(() => expect(onUpdate).toHaveBeenCalled())
    expect(put).toHaveBeenCalledWith('/api/user/setting', {
      ...settings,
      quota_warning_threshold: 2700,
      record_ip_log: false,
    })
  })
})
