import axe from 'axe-core'
import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { MemoryRouter } from 'react-router-dom'
import { TooltipProvider } from '@/components/ui/tooltip'
import Styleguide from '@/app/pages/styleguide'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

/** Phase 1 DoD: the styleguide must be axe-clean in all four combinations. */
async function expectAxeClean(dir: 'ltr' | 'rtl', theme: 'light' | 'dark'): Promise<void> {
  const container = document.createElement('div')
  container.setAttribute('dir', dir)
  container.className = theme
  document.body.appendChild(container)

  render(
    <MemoryRouter>
      <TooltipProvider>
        <Styleguide />
      </TooltipProvider>
    </MemoryRouter>,
    { container, baseElement: document.body },
  )

  const results = await axe.run(container, {
    runOnly: ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'],
  })
  const serious = results.violations.filter((v) => v.impact === 'serious' || v.impact === 'critical')
  expect(serious.map((v) => `${v.id}: ${v.help}`)).toEqual([])

  container.remove()
}

describe('styleguide accessibility', () => {
  afterEach(() => {
    document.body.innerHTML = ''
  })

  it('is clean in ltr light', async () => {
    await expectAxeClean('ltr', 'light')
  })

  it('is clean in ltr dark', async () => {
    await expectAxeClean('ltr', 'dark')
  })

  it('is clean in rtl light', async () => {
    await expectAxeClean('rtl', 'light')
  })

  it('is clean in rtl dark', async () => {
    await expectAxeClean('rtl', 'dark')
  })

  it('renders the canvas with test id', () => {
    render(
      <MemoryRouter>
        <TooltipProvider>
          <Styleguide />
        </TooltipProvider>
      </MemoryRouter>,
    )
    expect(screen.getByTestId('styleguide-canvas')).toBeInTheDocument()
  })
})
