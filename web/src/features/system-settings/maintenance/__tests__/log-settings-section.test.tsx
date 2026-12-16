import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { LogSettingsSection } from '../log-settings-section'

afterEach(() => vi.restoreAllMocks())

test('saves the log filter choices independently of recording and refreshes the cached choices', async () => {
  vi.spyOn(api, 'get').mockImplementation(async (url) => ({
    data: { success: true, data: url === '/api/option/' ? [] : null },
  }))
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true } })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const key = ['usage-logs', 'filter-options', 'status-codes']
  client.setQueryData(key, [200])
  const user = userEvent.setup()
  const actions = document.createElement('div')
  document.body.append(actions)
  try {
    render(
      <QueryClientProvider client={client}>
        <SettingsPageProvider actionsContainer={actions}>
          <LogSettingsSection
            defaultValues={{
              LogConsumeEnabled: true,
              LogFilterStatusCodes: '200,429',
              'log_setting.user_export_enabled': true,
              'log_setting.max_range_days': 365,
            }}
          />
        </SettingsPageProvider>
      </QueryClientProvider>
    )
    const field = screen.getByRole('textbox', {
      name: 'Usage log status codes',
    })
    expect(field).toHaveValue('200,429')
    const save = screen.getByRole('button', { name: 'Save log settings' })
    await user.clear(field)
    await user.type(field, '600')
    await user.click(save)
    expect(await screen.findByText('Invalid status code rules')).toBeVisible()
    expect(put).not.toHaveBeenCalled()
    await user.clear(field)
    await user.type(field, '429，200,500-502,429')
    await user.click(save)
    await waitFor(() =>
      expect(put).toHaveBeenCalledWith('/api/option/', {
        key: 'LogFilterStatusCodes',
        value: '200,429,500-502',
      })
    )
    expect(put).toHaveBeenCalledTimes(1)
    expect(client.getQueryState(key)?.isInvalidated).toBe(true)
  } finally {
    actions.remove()
    client.clear()
  }
})
