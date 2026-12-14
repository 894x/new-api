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
import { act, fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import {
  afterAll,
  afterEach,
  beforeAll,
  describe,
  expect,
  it,
  vi,
} from 'vitest'

import { TooltipProvider } from '@/components/ui/tooltip'

import { StudioApiWorkbench } from '../components/studio-api-workbench'
import {
  buildCodeSnippet,
  buildEndpointPath,
  cycleBackdropEffect,
  resolveGatewayBaseOrigin,
} from '../lib/studio-workbench'

vi.mock('@tanstack/react-router', () => ({
  Link: (props: { to: string; children: ReactNode; className?: string }) => (
    <a href={props.to} className={props.className}>
      {props.children}
    </a>
  ),
}))

vi.mock('@/hooks/use-status', () => ({
  useStatus: () => ({
    status: {
      HeaderNavModules: { pricing: false },
      server_address: 'https://gateway.example.com/',
      docs_link: 'https://docs.newapi.pro',
    },
    loading: false,
    error: null,
  }),
}))

function renderWorkbench(isAuthenticated = false) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={queryClient}>
      <TooltipProvider>
        <StudioApiWorkbench isAuthenticated={isAuthenticated} />
      </TooltipProvider>
    </QueryClientProvider>
  )
}

describe('studio-workbench helpers', () => {
  it('normalizes configured server address by stripping trailing slash and /v1', () => {
    expect(resolveGatewayBaseOrigin('https://api.acme.dev/v1/')).toBe(
      'https://api.acme.dev'
    )
    expect(resolveGatewayBaseOrigin('https://api.acme.dev///')).toBe(
      'https://api.acme.dev'
    )
  })

  it('builds protocol-specific endpoint paths including Gemini model interpolation', () => {
    expect(buildEndpointPath('chat', 'gpt-4.1')).toBe('/v1/chat/completions')
    expect(buildEndpointPath('responses', 'gpt-5')).toBe('/v1/responses')
    expect(buildEndpointPath('claude', 'claude-sonnet-4-6')).toBe(
      '/v1/messages'
    )
    expect(buildEndpointPath('gemini', 'gemini-2.5-pro')).toBe(
      '/v1beta/models/gemini-2.5-pro:generateContent'
    )
  })

  it('escapes quotes and newlines safely when generating curl, python, and node snippets', () => {
    const curl = buildCodeSnippet({
      origin: 'https://api.acme.dev',
      protocol: 'chat',
      language: 'curl',
      modelId: 'gpt-4.1',
      prompt: `Say "hi" & don't fail`,
    })
    expect(curl).toContain('https://api.acme.dev/v1/chat/completions')
    expect(curl).toContain('\\"hi\\"')
    expect(curl).toContain("'\"'\"'")

    const python = buildCodeSnippet({
      origin: 'https://api.acme.dev',
      protocol: 'claude',
      language: 'python',
      modelId: 'claude-sonnet-4-6',
      prompt: 'Line 1\nLine 2',
    })
    expect(python).toContain('from anthropic import Anthropic')
    expect(python).toContain('base_url="https://api.acme.dev"')
    expect(python).toContain('Line 1\\nLine 2')

    const js = buildCodeSnippet({
      origin: 'https://api.acme.dev',
      protocol: 'gemini',
      language: 'javascript',
      modelId: 'gemini-2.5-pro',
      prompt: 'Hello Gemini',
    })
    expect(js).toContain('@google/genai')
    expect(js).toContain('model: "gemini-2.5-pro"')
  })

  it('cycles backdrop effects deterministically and recovers from unknown values', () => {
    expect(cycleBackdropEffect('orbit')).toBe('resonance')
    expect(cycleBackdropEffect('resonance')).toBe('stream')
    expect(cycleBackdropEffect('stream')).toBe('none')
    expect(cycleBackdropEffect('none')).toBe('orbit')
  })
})

describe('StudioApiWorkbench', () => {
  const originalGetAnimations = Element.prototype.getAnimations

  beforeAll(() => {
    if (!Element.prototype.getAnimations) {
      Object.defineProperty(Element.prototype, 'getAnimations', {
        configurable: true,
        writable: true,
        value: () => [],
      })
    }
  })

  afterAll(() => {
    if (originalGetAnimations) {
      Element.prototype.getAnimations = originalGetAnimations
    }
  })

  describe('ambient model rotation', () => {
    afterEach(() => {
      vi.useRealTimers()
      vi.unstubAllGlobals()
      vi.restoreAllMocks()
    })

    function advanceRotation(steps = 1) {
      act(() => {
        vi.advanceTimersByTime(steps * 4200)
      })
    }

    function renderAnimatedWorkbench() {
      const matchMedia = window.matchMedia
      vi.stubGlobal('matchMedia', (query: string) => ({
        ...matchMedia(query),
        matches: false,
      }))
      vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
      return renderWorkbench()
    }

    it('cycles the highlight and palette every 4.2s without changing the API example', () => {
      const { container } = renderAnimatedWorkbench()
      const backdrop = container.querySelector<HTMLElement>('.studio-backdrop')
      const code = container.querySelector('code')?.textContent
      expect(code).toContain('gpt-4.1')
      expect(
        container.querySelector('.studio-orbit-node.is-active')
      ).toHaveTextContent('OpenAI')
      advanceRotation()
      expect(
        container.querySelector('.studio-orbit-node.is-active')
      ).toHaveTextContent('GLM')
      expect(backdrop?.style.getPropertyValue('--studio-brand-rgb')).toBe(
        '56, 89, 255'
      )
      expect(
        screen.getByRole('button', { name: 'Select model' })
      ).toHaveTextContent('gpt-4.1')
      expect(container.querySelector('code')?.textContent).toBe(code)
      advanceRotation(7)
      expect(
        container.querySelector('.studio-orbit-node.is-active')
      ).toHaveTextContent('OpenAI')
    })

    it('locks the background to an explicit model choice, even when reselecting the default', () => {
      const { container } = renderAnimatedWorkbench()
      advanceRotation()
      fireEvent.click(screen.getByRole('button', { name: 'Select model' }))
      fireEvent.click(screen.getByRole('button', { name: /gpt-4\.1/ }))
      advanceRotation(3)
      expect(
        container.querySelector('.studio-orbit-node.is-active')
      ).toHaveTextContent('OpenAI')
    })

    it('pauses when hidden or in minimal mode and resumes from the same provider', () => {
      const { container } = renderAnimatedWorkbench()
      const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(true)
      advanceRotation()
      expect(
        container.querySelector('.studio-orbit-node.is-active')
      ).toHaveTextContent('OpenAI')
      hidden.mockReturnValue(false)
      const toggle = screen.getByRole('button', { name: 'Ambient: Orbit' })
      fireEvent.click(toggle)
      advanceRotation()
      expect(container.querySelector('.studio-backdrop')).toHaveAttribute(
        'data-active-provider',
        'zhipu'
      )
      fireEvent.click(toggle)
      advanceRotation()
      expect(container.querySelector('.studio-backdrop')).toHaveAttribute(
        'data-active-provider',
        'qwen'
      )
      fireEvent.click(toggle)
      expect(container.querySelector('.studio-backdrop')).toBeNull()
      advanceRotation()
      fireEvent.click(toggle)
      expect(
        container.querySelector('.studio-orbit-node.is-active')
      ).toHaveTextContent('Qwen')
      advanceRotation()
      expect(
        container.querySelector('.studio-orbit-node.is-active')
      ).toHaveTextContent('Kimi')
    })

    it('keeps reduced motion static while still reflecting manual model changes', () => {
      vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
      const { container } = renderWorkbench()
      advanceRotation(2)
      expect(
        container.querySelector('.studio-orbit-node.is-active')
      ).toHaveTextContent('OpenAI')
      fireEvent.click(screen.getByRole('button', { name: 'Select model' }))
      fireEvent.click(screen.getByRole('button', { name: /gemini-2\.5-pro/i }))
      expect(
        container.querySelector('.studio-orbit-node.is-active')
      ).toHaveTextContent('Gemini')
    })
  })

  it('updates endpoint and code snippet when switching protocol, language, and prompt', async () => {
    const user = userEvent.setup()
    renderWorkbench(false)

    expect(screen.getByText('/v1/chat/completions')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Get Started' })).toHaveAttribute(
      'href',
      '/sign-up'
    )

    await user.click(screen.getByRole('button', { name: 'Claude' }))
    expect(screen.getByText('/v1/messages')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Claude' })).toHaveAttribute(
      'aria-pressed',
      'true'
    )

    const pythonButtons = screen.getAllByRole('button', { name: 'Python' })
    expect(pythonButtons).toHaveLength(1)
    await user.click(pythonButtons[0])
    expect(
      screen.getByText(/from anthropic import Anthropic/)
    ).toBeInTheDocument()

    const promptInput = screen.getByLabelText('Test prompt')
    await user.type(promptInput, 'Ping gateway')
    expect(screen.getByText(/Ping gateway/)).toBeInTheDocument()
  })

  it('filters models in the picker and switches active model and default protocol', async () => {
    const user = userEvent.setup()
    renderWorkbench(true)

    expect(
      screen.getByRole('link', { name: 'Go to Dashboard' })
    ).toHaveAttribute('href', '/dashboard')

    await user.click(screen.getByRole('button', { name: 'Select model' }))
    const searchInput = screen.getByLabelText('Search models...')

    await user.type(searchInput, 'nonexistent-model-xyz')
    expect(screen.getByText('No matching models')).toBeInTheDocument()

    await user.clear(searchInput)
    await user.type(searchInput, 'gemini-2.5-pro')
    await user.click(screen.getByRole('button', { name: /gemini-2\.5-pro/i }))

    expect(
      screen.getByText('/v1beta/models/gemini-2.5-pro:generateContent')
    ).toBeInTheDocument()
  })

  it('bounds the model picker list inside the popover panel so long lists scroll instead of overflowing', async () => {
    const user = userEvent.setup()
    renderWorkbench(false)

    await user.click(screen.getByRole('button', { name: 'Select model' }))

    const searchInput = screen.getByLabelText('Search models...')
    const popover = searchInput.closest('[data-slot="popover-content"]')
    const scrollArea = popover?.querySelector('[data-slot="scroll-area"]')
    const viewport = popover?.querySelector(
      '[data-slot="scroll-area-viewport"]'
    )

    expect(popover).toHaveClass('overflow-hidden', 'max-h-(--available-height)')
    expect(searchInput.parentElement).toHaveClass('shrink-0')
    expect(scrollArea).toHaveClass(
      'flex',
      'flex-col',
      'overflow-hidden',
      'min-h-0',
      'max-h-[248px]'
    )
    expect(viewport).toHaveClass('min-h-0', 'flex-auto')
    expect(
      viewport?.contains(screen.getByRole('button', { name: /MiniMax-M1/i }))
    ).toBe(true)
  })

  it('cycles ambient backdrop effect when clicking the ambient toggle button', async () => {
    const user = userEvent.setup()
    renderWorkbench(false)

    const toggle = screen.getByRole('button', { name: 'Ambient: Orbit' })
    await user.click(toggle)
    expect(
      screen.getByRole('button', { name: 'Ambient: Resonance' })
    ).toBeInTheDocument()
  })
})
