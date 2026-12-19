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
import { StudioSvg } from '@/components/icons/studio-svg'

import type { Agent } from '../agents'

const drawings = {
  codex: (
    <>
      <path
        fill='#a3c2ff'
        d='M6 18C.5 17 1 10 5 9C5 2 15 1 17 7C23 6 24 16 19 18L15 18L11 22V18Z'
      />
      <path d='m7 10 3 2-3 2m6 0h4' />
    </>
  ),
  'claude-code': (
    <>
      <path fill='#ffb18a' d='M5 9V5h14v4h3v6h-3v4h-3v-3H8v3H5v-4H2V9Z' />
      <path d='M8 9v2m8-2v2m-6 2q2 2 4 0' />
    </>
  ),
  gemini: (
    <>
      <path
        fill='#bfadff'
        d='M11 2Q12 11 22 12Q13 13 12 22Q10 13 2 12Q10 10 11 2Z'
      />
      <path stroke='#ed9d37' d='M19 2v5m-2.5-2.5h5' />
      <path d='M10 11v1m4-1v1' />
    </>
  ),
  opencode: (
    <>
      <path fill='#cad4e6' d='M4 4Q12 2 20 4L21 19Q13 22 4 20Z' />
      <path fill='#fff' d='M8 8h9v8H8z' />
      <path d='M10.5 11v1m4-1v1' />
    </>
  ),
  'qwen-code': (
    <>
      <path
        fill='#b3a3ff'
        d='m12 2 2 3h5l3 5-2 3 2 4-3 4h-5l-2 1.5-2-3H5l-3-5 2-3-2-4 3-4h5Z'
      />
      <path fill='#e1d9ff' d='M7 8q5 2 9-2-1 5 3 8-5-1-8 4 0-4-6-6Z' />
      <path d='M10 11v1m4-1v1' />
    </>
  ),
  'kimi-code': (
    <>
      <path
        fill='#a3c2ff'
        d='M4 4q3-.6 5 0v6l6-6 5 1-7 7 8 8h-7l-5-5v5H4Q3 12 4 4Z'
      />
      <path d='M5.5 9v1m2-1v1' />
      <path fill='#ffcd73' d='M18 3q0-2 2-2t2 2q0 2-2 2h-2Z' />
    </>
  ),
  'codebuddy-code': (
    <>
      <path d='m7 7 2-4h6l2 4' fill='#b0e6fd' />
      <path d='M3 8Q12 6 21 8l1 11q-10 3-20 0Z' fill='#8eb8ff' />
      <path d='m7 11 3.5 2.5L7 16m6 0h4' />
    </>
  ),
  openclaw: (
    <>
      <path
        d='M8 13Q1 12 2 5l3 2 2-4q4 5 1 10m8 0q7-1 6-8l-3 2-2-4q-4 5-1 10'
        fill='#ff8783'
      />
      <path d='M5 16q0-7 7-7t7 7q0 5-7 5t-7-5Z' fill='#ffaaa0' />
      <path d='M9 14v1m6-1v1m-5 2q2 2 4 0' />
    </>
  ),
  hermes: (
    <>
      <path fill='#ffcd73' d='m4 17 2-4q0-8 6-8t6 8l2 4-6-1-2 5-2-5Z' />
      <path fill='#fff3cd' d='M7 13Q2 11 2 5l6 4m9 4q5-2 5-8l-6 4' />
      <path d='M10 12v1m4-1v1' />
    </>
  ),
  aider: (
    <>
      <path
        fill='#8adeb7'
        d='M3 17 10 5q2-4 4 0l7 12q2 4-3 3l-6-3-6 3q-5 1-3-3Z'
      />
      <path d='M10 11v1m4-1v1m-4 2q2 2 4 0' />
    </>
  ),
  workbuddy: (
    <>
      <path d='M8 8V5q0-2 4-2t4 2v3' />
      <path d='M3 8q9-2 18 0l1 10q0 3-4 3H6q-4 0-4-3Z' fill='#81d7f9' />
      <path d='M3 8q1 9 9 9t9-9' fill='#ccf4ff' />
      <path d='M9 11v1m6-1v1' />
      <path d='M10 16h4v3h-4Z' fill='#ffcd73' />
    </>
  ),
  'trae-work': (
    <>
      <path d='M4 3q6-1 12 0l5 5-1 13q-9 1-17-1Z' fill='#b4eed5' />
      <path d='M16 3v5h5' fill='#fff' />
      <path d='M7 10h10v3h-3v5h-4v-5H7Z' fill='#67d8a4' />
    </>
  ),
  qwenpaw: (
    <>
      <ellipse cx='5' cy='10' rx='2.5' ry='3' fill='#bfadff' />
      <ellipse cx='11' cy='5.5' rx='2.5' ry='3.5' fill='#bfadff' />
      <ellipse cx='18.5' cy='8' rx='2.7' ry='3.5' fill='#bfadff' />
      <path d='M5 17q1-5 7-6 5-.5 8 6 1 6-7 3-10 4-8-3Z' fill='#d8caff' />
      <path d='M10 15.5v1m5-1v1' />
    </>
  ),
  'cc-switch': (
    <>
      <path fill='#8fe0db' d='M8 3h10q5 1 3 7H7q-7-2 1-7Z' />
      <circle cx='17' cy='6.5' r='2.7' fill='white' />
      <path fill='#fdbfa0' d='M6 14h11q7 2 1 7H6q-7-2 0-7Z' />
      <circle cx='7' cy='17.5' r='2.7' fill='white' />
    </>
  ),
  ccr: (
    <>
      <path fill='#ffb49c' d='M4 11Q12 9 20 11l1 8Q12 21 3 19Z' />
      <path d='M6 11 4 4m14 7 2-7M9 14v1m6-1v1m-5 2q2 1 4 0M9 6q3-3 6 0' />
    </>
  ),
  cursor: (
    <>
      <path fill='#c6c8f4' d='M4 3 21 11l-7 2 5 6-4 3-5-7-4 5Z' />
      <path d='M8 9v1m4 0v1M16 4l1-2m2 5 3-1' />
    </>
  ),
  trae: (
    <>
      <path d='M3 4q9-2 18 0l1 6-6 1-1 10-7-1V10l-6 1Z' fill='#8adeb7' />
      <path d='M9 6.5v1m6-1v1m-5 2q2 2 4 0' />
    </>
  ),
  codebuddy: (
    <>
      <path d='m7 7 2-4h6l2 4' fill='#b0e6fd' />
      <path d='M3 8Q12 6 21 8l1 9-5 1-4 4-2-4-9-1Z' fill='#8eb8ff' />
      <path d='m8 10-3 2 3 2m8-4 3 2-3 2m-6-3v1m4-1v1' />
    </>
  ),
  'qoder-cn': (
    <>
      <path d='M19 15Q24 4 13 3 3 2 3 12q0 10 11 8l6 2 2-4Z' fill='#a6e99b' />
      <path d='M7 11q0-5 5-4 6 0 4 6l-2-1-2 3q-5 1-5-4Z' fill='#efffe3' />
      <path d='M10 10v1m3-1v1' />
    </>
  ),
  zcode: (
    <>
      <path
        d='M4 4q8-2 17 0l-1 4-10 8 10-1 1 5q-9 2-18 0v-4l10-8-10 1Z'
        fill='#a3c2ff'
      />
      <path d='M8 5.5v1m4-1v1' />
      <path d='m17 12 3-2 2 2-3 2Z' fill='#ffb18a' />
    </>
  ),
  cline: (
    <>
      <path fill='#8ecbf7' d='M4 7Q12 5 20 7l1 11Q12 21 3 18Z' />
      <path d='M12 6V3M2 11v4m20-4v4M8 11v2m8-2v2m-6 2q2 2 4 0' />
      <circle cx='12' cy='3' r='1.5' fill='#ffce66' />
    </>
  ),
  kilo: (
    <>
      <path fill='#ffe37c' d='M4 4h6v6l6-6h5l-7 8 7 8h-7l-4-5v5H4Q2 12 4 4Z' />
      <path d='M5.5 9v1m2-1v1' />
    </>
  ),
  vscode: (
    <>
      <path fill='#8bcaff' d='m3 7 3-2 5 4 7-6 3 2v14l-4 2-6-6-5 4-3-2 5-5Z' />
      <path d='m12 12 5-4v8Z' fill='white' />
    </>
  ),
  continue: (
    <>
      <path
        fill='#b5dfa0'
        d='M20 6Q12-1 5 6q-6 7 1 13 8 6 15-3l-5-2q-7 5-7-2t7-2Z'
      />
      <path d='M12 11v1m4-1v1m2 0h4m-2-2 2 2-2 2' />
    </>
  ),
} satisfies Record<Agent['id'], React.ReactNode>

export function AgentIcon(props: { id: Agent['id']; size?: number }) {
  return (
    <StudioSvg
      size={props.size ?? 20}
      strokeWidth={1.55}
      stroke='#26334a'
      className='dark:stroke-slate-600'
    >
      {drawings[props.id]}
    </StudioSvg>
  )
}
