import { GridLayout, useContainerWidth } from 'react-grid-layout'
import type { ReactNode } from 'react'
import type { Layout } from 'react-grid-layout'
import { GRID_COLS, GRID_MARGIN, GRID_ROW_HEIGHT } from './dashboard-shared'
import 'react-grid-layout/css/styles.css'

/**
 * Lazy-loaded react-grid-layout wrapper. Dashboard-view and the public viewer
 * import this module dynamically so RGL and its CSS stay out of the main
 * bundle. The container is forced LTR because RGL computes physical pixel
 * offsets; each card sets its own direction for text.
 */
export default function RglGrid({
  layout,
  editMode,
  onLayoutChange,
  children,
}: {
  layout: Layout
  editMode: boolean
  onLayoutChange: (layout: Layout) => void
  children: ReactNode
}) {
  const { width, mounted, containerRef } = useContainerWidth()
  return (
    <div ref={containerRef} dir="ltr">
      {mounted && (
        <GridLayout
          width={width}
          layout={layout}
          gridConfig={{ cols: GRID_COLS, rowHeight: GRID_ROW_HEIGHT, margin: GRID_MARGIN }}
          dragConfig={{ enabled: editMode, handle: '.dash-card-drag' }}
          resizeConfig={{ enabled: editMode }}
          onLayoutChange={onLayoutChange}
        >
          {children}
        </GridLayout>
      )}
    </div>
  )
}
