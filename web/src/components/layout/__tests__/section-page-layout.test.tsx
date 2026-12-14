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
import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, expect, it } from 'vitest'

import { PageFooterPortal } from '../components/page-footer'
import { SectionPageLayout } from '../components/section-page-layout'

afterEach(cleanup)

it.each([false, true])(
  'aligns the heading, actions, content and footer at 1600px with fixedContent=%s',
  (fixedContent) => {
    render(
      <SectionPageLayout fixedContent={fixedContent}>
        <SectionPageLayout.Title>Overview</SectionPageLayout.Title>
        <SectionPageLayout.Actions>Refresh</SectionPageLayout.Actions>
        <SectionPageLayout.Content>
          <p>Records</p>
          <PageFooterPortal>Pagination</PageFooterPortal>
        </SectionPageLayout.Content>
      </SectionPageLayout>
    )

    for (const label of ['Overview', 'Refresh', 'Records', 'Pagination']) {
      expect(screen.getByText(label).closest('.mx-auto')).toHaveClass(
        'w-full',
        'min-w-0',
        'max-w-[1600px]'
      )
    }
    expect(screen.getByRole('heading')).toHaveClass('text-xl')
    expect(screen.getByRole('heading').closest('.mx-auto')).toHaveClass(
      'sm:pt-1',
      'sm:pb-2'
    )
    expect(screen.getByText('Pagination').closest('.mx-auto')).toHaveClass(
      'sm:py-2'
    )
    const content = screen.getByText('Records')
    if (fixedContent) {
      expect(content.closest('.mx-auto')).toHaveClass('h-full')
      expect(content.closest('.overflow-auto')).toBeNull()
    } else {
      expect(content.closest('.overflow-auto')).not.toContainElement(
        screen.getByRole('heading')
      )
    }
  }
)

it('leaves the full width available to dense tables and their headings', () => {
  render(
    <SectionPageLayout width='full' fixedContent>
      <SectionPageLayout.Title>Channels</SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <p>Channel list</p>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )

  expect(screen.getByRole('heading').closest('.mx-auto')).toBeNull()
  expect(screen.getByText('Channel list').closest('.mx-auto')).toBeNull()
})
