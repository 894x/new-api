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
import { render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import { Footer } from '../components/footer'

const mockSystemConfig = {
  systemName: 'New API',
  logo: '/logo.png',
  footerHtml: '',
  demoSiteEnabled: false,
}

const mockStatus = {
  user_agreement_enabled: false,
  privacy_policy_enabled: false,
}

vi.mock('@tanstack/react-router', () => ({
  Link: (props: { to: string; children: ReactNode; className?: string }) => (
    <a href={props.to} className={props.className}>
      {props.children}
    </a>
  ),
}))

vi.mock('@/hooks/use-system-config', () => ({
  useSystemConfig: () => mockSystemConfig,
}))

vi.mock('@/hooks/use-status', () => ({
  useStatus: () => ({ status: mockStatus, loading: false, error: null }),
}))

describe('Footer', () => {
  beforeEach(() => {
    mockSystemConfig.systemName = 'New API'
    mockSystemConfig.footerHtml = ''
    mockStatus.user_agreement_enabled = false
    mockStatus.privacy_policy_enabled = false
  })

  it('avoids duplicate copyright lines when systemName is default New API', () => {
    render(<Footer variant='studio' />)

    expect(
      screen.queryByText(/footer\.defaultCopyright/)
    ).not.toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'New API' })).toHaveAttribute(
      'href',
      'https://github.com/QuantumNous/new-api'
    )
    expect(
      screen.queryByText('Powerful API Management Platform')
    ).not.toBeInTheDocument()
  })

  it('renders both custom site copyright and project attribution when systemName is customized', () => {
    mockSystemConfig.systemName = 'Acme Gateway'
    render(<Footer variant='studio' />)

    expect(screen.getByText(/Acme Gateway/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'New API' })).toHaveAttribute(
      'href',
      'https://github.com/QuantumNous/new-api'
    )
  })

  it('preserves legal links and custom footerHtml without duplicating auto copyright in studio variant', () => {
    mockSystemConfig.systemName = 'Acme Gateway'
    mockSystemConfig.footerHtml = '<p>Custom ICP 12345</p>'
    mockStatus.user_agreement_enabled = true
    mockStatus.privacy_policy_enabled = true

    render(<Footer variant='studio' />)

    expect(screen.getByText('Custom ICP 12345')).toBeInTheDocument()
    expect(screen.queryByText(/Acme Gateway/)).not.toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'New API' })).toHaveAttribute(
      'href',
      'https://github.com/QuantumNous/new-api'
    )
    expect(
      screen.getByRole('link', { name: 'User Agreement' })
    ).toHaveAttribute('href', '/user-agreement')
    expect(
      screen.getByRole('link', { name: 'Privacy Policy' })
    ).toHaveAttribute('href', '/privacy-policy')
  })
})
