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
import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import { afterEach, expect, it, onTestFinished, vi } from 'vitest'

import zh from '@/i18n/locales/zh.json'
import { api } from '@/lib/api'
import type { FriendLink } from '@/lib/friend-links'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { FriendLinksSection } from '../friend-links-section'

const first = {
  tooltip: 'One',
  url: 'https://one.example',
  icon_url: 'https://one.example/icon.png',
}
const second = {
  tooltip: 'Two',
  url: 'https://two.example',
  icon_url: 'https://two.example/icon.png',
}

function renderEditor(links: FriendLink[]) {
  const client = new QueryClient()
  const actions = document.createElement('div')
  document.body.append(actions)
  onTestFinished(() => actions.remove())
  client.setQueryData(['status'], {})
  render(
    <QueryClientProvider client={client}>
      <SettingsPageProvider actionsContainer={actions}>
        <FriendLinksSection links={links} />
      </SettingsPageProvider>
    </QueryClientProvider>
  )
  return client
}

afterEach(() => {
  vi.restoreAllMocks()
})

it('switches friend link controls from English to Simplified Chinese with the site language', async () => {
  const instance = createInstance()
  await instance.init({
    lng: 'en',
    fallbackLng: 'en',
    resources: { en: { translation: {} }, zhCN: zh },
  })
  render(
    <I18nextProvider i18n={instance}>
      <QueryClientProvider client={new QueryClient()}>
        <FriendLinksSection links={[]} />
      </QueryClientProvider>
    </I18nextProvider>
  )
  expect(screen.getByRole('button', { name: 'Add friend link' })).toBeVisible()
  await act(async () => {
    await instance.changeLanguage('zhCN')
  })
  expect(screen.getByRole('heading', { name: '友情链接' })).toBeVisible()
  expect(screen.getByRole('button', { name: '添加友链' })).toBeVisible()
  expect(screen.getByText('暂无友链')).toBeInTheDocument()
})

it('blocks invalid fields, saves a corrected link and refreshes the shared status', async () => {
  const user = userEvent.setup()
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true } })
  const client = renderEditor([])
  const save = screen.getByRole('button', { name: 'Save Changes' })
  expect(save).toBeDisabled()
  await user.click(screen.getByRole('button', { name: 'Add friend link' }))
  const url = screen.getByLabelText('Link URL')
  const tooltip = screen.getByLabelText('Tooltip text')
  const icon = screen.getByLabelText('Link icon')
  await user.type(url, 'javascript:alert(1)')
  await user.type(tooltip, 'A'.repeat(81))
  await user.type(icon, 'http://example.com/icon.png')
  await user.click(save)
  expect(
    await screen.findByText('Enter a valid HTTP or HTTPS URL.')
  ).toBeVisible()
  for (const input of [url, tooltip, icon]) {
    expect(input).toHaveAttribute('aria-invalid', 'true')
    await user.clear(input)
  }
  expect(put).not.toHaveBeenCalled()
  await user.type(url, first.url)
  await user.type(tooltip, ' One ')
  await user.type(icon, first.icon_url)
  await user.click(save)
  await waitFor(() =>
    expect(put).toHaveBeenCalledWith('/api/option/', {
      key: 'FriendLinks',
      value: JSON.stringify([first]),
    })
  )
  expect(client.getQueryState(['status'])?.isInvalidated).toBe(true)
  expect(save).toBeDisabled()
})

it('preserves the new order after a failed save and allows retry', async () => {
  const user = userEvent.setup()
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValueOnce({ data: { success: false, message: 'Failed' } })
    .mockResolvedValueOnce({ data: { success: true } })
  renderEditor([first, second])
  expect(screen.getAllByRole('button', { name: 'Move up' })[0]).toBeDisabled()
  await user.click(screen.getAllByRole('button', { name: 'Move down' })[0])
  const save = screen.getByRole('button', { name: 'Save Changes' })
  await user.click(save)
  await waitFor(() => expect(save).toBeEnabled())
  expect(screen.getAllByLabelText('Tooltip text')[0]).toHaveValue('Two')
  await user.click(save)
  await waitFor(() => expect(save).toBeDisabled())
  expect(put).toHaveBeenLastCalledWith('/api/option/', {
    key: 'FriendLinks',
    value: JSON.stringify([second, first]),
  })
})

it('requires confirmation before removing the last link and saves an empty list', async () => {
  const user = userEvent.setup()
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true } })
  renderEditor([first])
  await user.click(screen.getByRole('button', { name: 'Remove friend link' }))
  expect(screen.getByRole('alertdialog')).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Remove' }))
  expect(await screen.findByText('No friend links yet')).toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Save Changes' }))
  await waitFor(() =>
    expect(put).toHaveBeenCalledWith('/api/option/', {
      key: 'FriendLinks',
      value: '[]',
    })
  )
})
