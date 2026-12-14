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
import { useMemo } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { useStatus } from '@/hooks/use-status'

import { gatewayOrigin } from '../agents'

export function DocumentCopyActions(props: { frame: Document }) {
  const { t } = useTranslation()
  const { status } = useStatus()
  const origin = gatewayOrigin(
    typeof status?.server_address === 'string'
      ? status.server_address
      : undefined
  )
  // Capture the published text before adding controls to the iframe.
  const targets = useMemo(() => {
    const blocks = [...props.frame.querySelectorAll('pre')].map((node) => ({
      node,
      value: node.textContent ?? '',
    }))
    const params = [
      ...props.frame.querySelectorAll('tbody td:first-child > code:only-child'),
    ].map((node) => ({
      node: node.parentElement,
      value: node.textContent?.trim() ?? '',
    }))
    const endpoints = [
      ...props.frame.querySelectorAll('section > p > code:only-child'),
    ].flatMap((node) => {
      const match = node.textContent
        ?.trim()
        .match(/^(GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS)\s+(\/[^\s]+)$/i)
      const row = node.parentElement
      return match && row ? [{ node: row, path: match[2] }] : []
    })
    return { blocks, params, endpoints }
  }, [props.frame])
  return (
    <>
      {targets.blocks.map(
        ({ node, value }, index) =>
          value.trim() &&
          createPortal(
            <CopyButton
              className='doc-copy'
              aria-label={t('Copy code')}
              value={value}
            />,
            node,
            `code-${index}`
          )
      )}
      {targets.params.map(
        ({ node, value }, index) =>
          node &&
          value &&
          createPortal(
            <span className='param-copy' title={t('Copy parameter name')}>
              <CopyButton
                className='inline-copy'
                aria-label={`${t('Copy parameter name')} ${value}`}
                value={value}
              />
            </span>,
            node,
            `param-${index}`
          )
      )}
      {targets.endpoints.map(({ node, path }, index) =>
        createPortal(
          <>
            <span title={t('Copy path')}>
              <CopyButton
                className='inline-copy'
                aria-label={t('Copy path')}
                value={path}
              />
            </span>
            <CopyButton
              className='inline-copy url-copy'
              aria-label={t('Copy full URL')}
              value={origin + path}
            >
              {t('Copy full URL')}
            </CopyButton>
          </>,
          node,
          `endpoint-${index}`
        )
      )}
    </>
  )
}
