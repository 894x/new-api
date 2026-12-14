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
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'

import { AnimateInView } from '@/components/animate-in-view'
import { FAQList } from '@/components/faq-list'
import { BarChart3, Code2, Route, ShieldCheck } from '@/components/icons'
import { useFAQ } from '@/features/dashboard/hooks/use-status-data'
import { useStatus } from '@/hooks/use-status'

interface StudioGuideSectionProps {
  isAuthenticated?: boolean
}

export function StudioGuideSection(props: StudioGuideSectionProps) {
  const { t } = useTranslation()
  const { status } = useStatus()
  const { items, loading } = useFAQ()
  const questions = Array.isArray(items)
    ? items.filter(
        (item) =>
          typeof item?.question === 'string' &&
          item.question.trim() &&
          typeof item.answer === 'string' &&
          item.answer.trim()
      )
    : []
  const faq = questions.length
    ? questions
    : [
        {
          question: t('Where do I get an API key?'),
          answer: t(
            'Sign in, open API Keys in the console and create a key for your application.'
          ),
        },
        {
          question: t('Can I keep using my current SDK?'),
          answer: t(
            'Choose the matching protocol in the workbench above. Use the example to set the base URL, API key and model in your client.'
          ),
        },
        {
          question: t('Does the sample prompt send a request?'),
          answer: t(
            'Typing updates the code preview only. Run the example in your own environment to send a request.'
          ),
        },
        {
          question: t('Where can I check the cost of a request?'),
          answer: t(
            'Open Usage Logs in the console and find the request by model and time to see its cost.'
          ),
        },
      ]
  const docsUrl =
    (status?.docs_link as string | undefined) || 'https://docs.newapi.pro'
  const isExternalDocs = docsUrl.startsWith('http')

  const capabilities = [
    {
      id: 'protocol',
      icon: Code2,
      title: t('Multi-protocol compatibility'),
      desc: t(
        'Native support for OpenAI Chat, Responses, Claude Messages, and Gemini endpoints with zero SDK lock-in.'
      ),
    },
    {
      id: 'routing',
      icon: Route,
      title: t('Intelligent channel routing'),
      desc: t(
        'Weighted load balancing, automatic failover, and rate-limit protection across 50+ upstream providers.'
      ),
    },
    {
      id: 'billing',
      icon: BarChart3,
      title: t('Transparent billing'),
      desc: t(
        'Pay-as-you-go with real-time usage monitoring, token accounting, and per-key quota controls.'
      ),
    },
    {
      id: 'security',
      icon: ShieldCheck,
      title: t('Secure & Reliable'),
      desc: t(
        'Enterprise-grade security with scoped API keys, passkey sign-in, and comprehensive permission management.'
      ),
    },
  ]

  return (
    <section
      className='studio-guide'
      aria-label={t('Platform guide and capabilities')}
    >
      {/* Calm 2-column editorial guide mirroring llm-test-web */}
      <div className='studio-guide-grid'>
        <div>
          <h2>{t('How to connect an application?')}</h2>
          <p>
            {t(
              'Create an API key in the console, replace the SDK base URL with this gateway endpoint, and select any enabled model. Existing OpenAI, Claude, and Gemini clients work without code rewrites.'
            )}
          </p>
        </div>
        <div>
          <h2>{t('How do routing and billing work?')}</h2>
          <p>
            {t(
              'Requests are matched to healthy upstream channels by model, group, and weight with automatic retries. Token usage and cost are settled transparently per request in real time.'
            )}
          </p>
        </div>
      </div>

      {/* Borderless tonal milled-glass capability bento */}
      <div className='mt-9 grid grid-cols-1 gap-3.5 sm:grid-cols-2'>
        {capabilities.map((item, idx) => (
          <AnimateInView
            key={item.id}
            delay={idx * 70}
            animation='fade-up'
            className='studio-bento-card'
          >
            <div className='mb-3 flex items-center gap-2.5'>
              <span className='inline-flex size-8 shrink-0 items-center justify-center rounded-xl bg-[var(--studio-surface-active)] text-[var(--studio-signal)]'>
                <item.icon className='size-4' aria-hidden='true' />
              </span>
              <h3 className='text-[14px] font-semibold text-[var(--studio-foreground)]'>
                {item.title}
              </h3>
            </div>
            <p className='text-[13px] leading-[1.68] text-[var(--studio-text-secondary)]'>
              {item.desc}
            </p>
          </AnimateInView>
        ))}
      </div>

      {!loading && status?.faq_enabled !== false && (
        <section
          aria-labelledby='studio-faq-title'
          className='mt-12 border-t border-[var(--studio-divider)] pt-9 backdrop-blur-md'
        >
          <h2 id='studio-faq-title' className='text-2xl! tracking-tight'>
            {t('Frequently asked questions')}
          </h2>
          <FAQList
            items={faq}
            className='mt-4 **:data-[slot=accordion-trigger]:py-4'
          />
        </section>
      )}

      {/* Understated bottom links */}
      <nav className='studio-guide-links' aria-label={t('Quick links')}>
        <Link to='/pricing'>{t('Model Pricing')}</Link>
        <span aria-hidden='true'>·</span>
        {isExternalDocs ? (
          <a href={docsUrl} target='_blank' rel='noopener noreferrer'>
            {t('API Documentation')}
          </a>
        ) : (
          <Link to={docsUrl}>{t('API Documentation')}</Link>
        )}
        <span aria-hidden='true'>·</span>
        <Link to={props.isAuthenticated ? '/dashboard' : '/sign-up'}>
          {props.isAuthenticated ? t('Go to Dashboard') : t('Get Started')}
        </Link>
      </nav>
    </section>
  )
}
