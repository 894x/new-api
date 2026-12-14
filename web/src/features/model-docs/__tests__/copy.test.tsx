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
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, test } from 'vitest'

import { STATUS_QUERY_KEY } from '@/lib/status-query'

import { DocumentCopyActions } from '../components/document-copy-actions'

function renderDocument(html: string) {
  const client = new QueryClient()
  client.setQueryData(STATUS_QUERY_KEY, {
    server_address: 'https://api.example.org/gateway/v1/',
  })
  render(<iframe sandbox='allow-same-origin' title='document' />)
  const frame = screen.getByTitle<HTMLIFrameElement>('document').contentDocument
  if (!frame) throw new Error('Missing frame document')
  frame.body.innerHTML = html
  render(
    <QueryClientProvider client={client}>
      <DocumentCopyActions frame={frame} />
    </QueryClientProvider>
  )
  return within(frame.body)
}

test('path and full URL copy omit the method and preserve a gateway path prefix exactly once', async () => {
  const user = userEvent.setup()
  const controls = renderDocument(
    '<section><p><code><b>POST</b> /v1/video/generations</code></p><p><code>optional value</code></p></section>'
  )
  expect(controls.getAllByRole('button')).toHaveLength(2)
  await user.click(controls.getByRole('button', { name: 'Copy path' }))
  expect(await navigator.clipboard.readText()).toBe('/v1/video/generations')
  await user.click(controls.getByRole('button', { name: 'Copy full URL' }))
  expect(await navigator.clipboard.readText()).toBe(
    'https://api.example.org/gateway/v1/video/generations'
  )
})

test('copying a parameter or sample preserves its exact text without adjacent values', async () => {
  const user = userEvent.setup()
  const controls = renderDocument(
    '<table><tbody><tr><td><code>metadata.content[].role</code></td><td><code>string</code></td></tr></tbody></table><pre><code>curl "https://example.org"\n  --data "{}"</code></pre>'
  )
  await user.click(
    controls.getByRole('button', {
      name: 'Copy parameter name metadata.content[].role',
    })
  )
  expect(await navigator.clipboard.readText()).toBe('metadata.content[].role')
  await user.click(controls.getByRole('button', { name: 'Copy code' }))
  expect(await navigator.clipboard.readText()).toBe(
    'curl "https://example.org"\n  --data "{}"'
  )
})
