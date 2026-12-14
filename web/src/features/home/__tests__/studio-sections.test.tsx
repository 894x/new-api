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
import { render, screen, within, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { TooltipProvider } from '@/components/ui/tooltip'
import { api } from '@/lib/api'

import { StudioApiWorkbench, StudioGuideSection } from '../components'
import StudioModelExplorer from '../components/studio-model-explorer'

vi.mock('@tanstack/react-router', () => ({
  Link: (props: {
    to: string
    params?: { modelId: string }
    children: ReactNode
  }) => (
    <a href={props.to.replace('$modelId', props.params?.modelId ?? '')}>
      {props.children}
    </a>
  ),
}))

function renderHome(children: ReactNode, status: Record<string, unknown> = {}) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 } },
  })
  client.setQueryData(['status'], status)
  render(
    <QueryClientProvider client={client}>
      <TooltipProvider>{children}</TooltipProvider>
    </QueryClientProvider>
  )
  return client
}

function model(name: string, endpoint: string) {
  return {
    model_name: name,
    supported_endpoint_types: [endpoint],
    quota_type: 1,
    model_price: 0.25,
    enable_groups: ['default'],
  }
}

afterEach(() => vi.restoreAllMocks())

describe('Studio model explorer', () => {
  it('limits the selection, includes different categories and filters by keyboard and click', async () => {
    const user = userEvent.setup()
    const longName = 'illustration-model-with-an-extra-long-name-for-mobile'
    vi.spyOn(api, 'get').mockResolvedValue({
      data: {
        success: true,
        vendors: [],
        data: [
          model('a', 'openai'),
          model('b', 'openai'),
          model('c', 'openai'),
          model('d', 'openai'),
          model('e', 'openai'),
          model('f', 'openai'),
          model('g', 'openai'),
          model(longName, 'image-generation'),
          model('qwen-coder', 'openai'),
        ],
      },
    })
    renderHome(<StudioModelExplorer onPreview={vi.fn()} />)
    const panel = await screen.findByRole('tabpanel')
    expect(within(panel).getAllByRole('heading')).toHaveLength(6)
    expect(within(panel).getByRole('heading', { name: longName })).toHaveClass(
      '[overflow-wrap:anywhere]'
    )
    expect(
      screen.getByRole('link', { name: 'View all models' })
    ).toHaveAttribute('href', '/pricing')
    expect(screen.queryByRole('tab', { name: 'Video' })).not.toBeInTheDocument()
    await user.click(screen.getByRole('tab', { name: 'Programming' }))
    expect(screen.getByRole('tabpanel')).toHaveTextContent('qwen-coder')
    await user.keyboard('{ArrowRight}{Enter}')
    expect(screen.getByRole('tab', { name: 'Image' })).toHaveAttribute(
      'aria-selected',
      'true'
    )
    const images = within(screen.getByRole('tabpanel'))
    expect(images.getAllByRole('heading')).toHaveLength(1)
    expect(images.getByRole('link', { name: /Details/ })).toHaveAttribute(
      'href',
      `/pricing/${longName}`
    )
    expect(images.getByRole('group', { name: 'Pricing' })).toHaveTextContent(
      '$0.25'
    )
    expect(
      images.queryByRole('button', { name: /Code samples/ })
    ).not.toBeInTheDocument()
  })

  it('switches to an advertised protocol and focuses the existing prompt without losing input', async () => {
    const user = userEvent.setup()
    vi.spyOn(api, 'get').mockResolvedValue({
      data: {
        success: true,
        vendors: [],
        data: [model('gpt-5', 'openai-response')],
      },
    })
    renderHome(<StudioApiWorkbench />)
    const input = screen.getByLabelText('Test prompt')
    await user.type(input, 'Hello there')
    await user.click(
      await screen.findByRole('button', { name: /Code samples.*gpt-5/ })
    )
    expect(input).toHaveFocus()
    expect(input).toHaveValue('Hello there')
    expect(screen.getByText('/v1/responses')).toBeVisible()
    expect(
      screen.getByRole('button', { name: 'Select model' })
    ).toHaveTextContent('gpt-5')
  })

  it.each([{ enabled: false }, { enabled: true, requireAuth: true }])(
    'skips restricted pricing for visitors with %o',
    (pricing) => {
      const query = vi.spyOn(api, 'get')
      renderHome(<StudioApiWorkbench />, { HeaderNavModules: { pricing } })
      expect(screen.getByLabelText('Test prompt')).toBeVisible()
      expect(query).not.toHaveBeenCalledWith('/api/pricing')
      expect(
        screen.queryByRole('region', { name: 'Explore models' })
      ).not.toBeInTheDocument()
    }
  )

  it.each([true, false])(
    'hides the section for empty or failed catalogs (success = %s)',
    async (success) => {
      vi.spyOn(api, 'get').mockResolvedValue({
        data: {
          success,
          vendors: [],
          data: success ? [] : [model('unavailable', 'openai')],
        },
      })
      const client = renderHome(<StudioModelExplorer onPreview={vi.fn()} />)
      await waitFor(() => expect(client.isFetching()).toBe(0))
      expect(
        screen.queryByRole('region', { name: 'Explore models' })
      ).not.toBeInTheDocument()
    }
  )
})

describe('Studio FAQ', () => {
  it('opens one default answer at a time and lets the keyboard close it', async () => {
    const user = userEvent.setup()
    renderHome(<StudioGuideSection />)
    const faq = within(
      screen.getByRole('region', { name: 'Frequently asked questions' })
    )
    const [first, second] = faq.getAllByRole('button')
    expect(first).toHaveAttribute('aria-expanded', 'false')
    await user.click(first)
    expect(first).toHaveAttribute('aria-expanded', 'true')
    expect(faq.getByText(/Sign in, open API Keys/)).toBeVisible()
    await user.click(second)
    expect(first).toHaveAttribute('aria-expanded', 'false')
    expect(second).toHaveAttribute('aria-expanded', 'true')
    await user.keyboard('{Enter}')
    expect(second).toHaveAttribute('aria-expanded', 'false')
  })

  it('uses configured Markdown answers instead of the defaults and skips blank entries', async () => {
    const user = userEvent.setup()
    renderHome(<StudioGuideSection />, {
      faq: [
        { question: 'Custom question', answer: '**Site answer**' },
        { question: '', answer: 'Empty' },
      ],
    })
    const faq = within(
      screen.getByRole('region', { name: 'Frequently asked questions' })
    )
    await user.click(faq.getByRole('button', { name: 'Custom question' }))
    expect(faq.getByText('Site answer')).toBeVisible()
    expect(faq.getAllByRole('button')).toHaveLength(1)
  })

  it('respects the disabled FAQ setting', () => {
    renderHome(<StudioGuideSection />, { faq_enabled: false })
    expect(
      screen.queryByRole('region', { name: 'Frequently asked questions' })
    ).not.toBeInTheDocument()
  })
})
