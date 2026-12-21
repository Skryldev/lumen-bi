import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import {
  AlertTriangle,
  Database,
  Inbox,
  Info,
} from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Separator } from '@/components/ui/separator'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { EmptyState, ErrorState } from '@/components/states/state-components'
import { Form, TextField } from '@/components/forms/form'
import { z } from 'zod'
import { formatNumber, formatMeasure } from '@/lib/format/numbers'
import { formatDate } from '@/lib/format/dates'
import { useUiStore } from '@/stores/ui'

const CAT_COLORS = [1, 2, 3, 4, 5, 6, 7, 8, 9, 10] as const

const demoSchema = z.object({
  name: z.string().min(2).max(40),
  email: z.string().email(),
})

/**
 * Hidden reference page for the design system. Preview controls force
 * direction and theme locally (via dir attribute on the wrapper and theme
 * class on a scoped container) so all four combinations are inspectable
 * on one screen.
 */
export default function Styleguide() {
  const { t } = useTranslation()
  const [dir, setDir] = useState<'ltr' | 'rtl'>('ltr')
  const [scope, setScope] = useState<'light' | 'dark'>('light')
  const [dialogOpen, setDialogOpen] = useState(false)
  const setLocale = useUiStore((s) => s.setLocale)
  const locale = useUiStore((s) => s.locale)

  return (
    <div className="mx-auto flex max-w-4xl flex-col gap-6">
      <div>
        <h1 className="text-xl font-semibold tracking-tight">{t('styleguide.title')}</h1>
        <p className="text-xs text-fg-muted">{t('styleguide.subtitle')}</p>
      </div>

      {/* Preview controls: flip direction + theme for the demo canvas only. */}
      <Card>
        <CardHeader>
          <CardTitle className="text-sm">{t('styleguide.controls')}</CardTitle>
        </CardHeader>
        <CardContent className="flex flex-wrap items-center gap-3">
          <div className="flex items-center gap-2">
            <Label htmlFor="sg-dir">{t('styleguide.direction')}</Label>
            <Select value={dir} onValueChange={(v) => setDir(v as 'ltr' | 'rtl')}>
              <SelectTrigger id="sg-dir" className="w-28">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="ltr">LTR (English)</SelectItem>
                <SelectItem value="rtl">RTL (فارسی)</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div className="flex items-center gap-2">
            <Label htmlFor="sg-scope">Theme</Label>
            <Select value={scope} onValueChange={(v) => setScope(v as 'light' | 'dark')}>
              <SelectTrigger id="sg-scope" className="w-28">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="light">Light</SelectItem>
                <SelectItem value="dark">Dark</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <Button size="sm" variant="outline" onClick={() => setLocale(locale === 'en' ? 'fa' : 'en')}>
            Toggle app locale
          </Button>
        </CardContent>
      </Card>

      {/* Demo canvas — scoped theme + direction. */}
      <div dir={dir} className={scope === 'dark' ? 'dark' : 'light'}>
        <div
          className="flex flex-col gap-6 rounded-lg border border-border p-4"
          style={{ background: 'var(--lumen-bg)', color: 'var(--lumen-fg)' }}
          data-testid="styleguide-canvas"
        >
          {/* Colors */}
          <section aria-label={t('styleguide.colors')} className="flex flex-col gap-2">
            <h2 className="text-sm font-semibold">{t('styleguide.colors')}</h2>
            <div className="flex flex-wrap items-center gap-2">
              {(['primary', 'accent', 'success', 'warning', 'danger', 'info'] as const).map((name) => (
                <div key={name} className="flex items-center gap-1.5">
                  <span
                    aria-hidden
                    className="inline-block size-6 rounded-md border border-border"
                    style={{ background: `var(--lumen-${name})` }}
                  />
                  <code className="text-2xs text-fg-muted">{name}</code>
                </div>
              ))}
            </div>
            <Separator />
            <p className="text-2xs text-fg-muted">{t('styleguide.categorical')}</p>
            <div className="flex flex-wrap gap-2">
              {CAT_COLORS.map((n) => (
                <span
                  key={n}
                  aria-hidden
                  className="inline-block size-6 rounded-md border border-border"
                  style={{ background: `var(--cat-${n})` }}
                />
              ))}
            </div>
          </section>

          {/* Typography + tabular numbers */}
          <section aria-label={t('styleguide.typography')} className="flex flex-col gap-2">
            <h2 className="text-sm font-semibold">{t('styleguide.typography')}</h2>
            <p className="text-2xs">12 — {t('app.tagline')}</p>
            <p className="text-xs">13 — {t('app.tagline')}</p>
            <p className="text-sm">14 — {t('app.tagline')}</p>
            <p className="text-base">16 — {t('app.tagline')}</p>
            <p className="text-lg">20 — {t('app.tagline')}</p>
            <p className="text-xl">24 — {t('app.tagline')}</p>
            <p className="text-2xl">32 — {t('app.tagline')}</p>
            <Separator />
            <table className="text-xs">
              <thead>
                <tr className="text-fg-subtle">
                  <th className="py-1 text-start font-medium">{t('styleguide.tableSample')}</th>
                  <th className="py-1 text-start font-medium">Measure</th>
                </tr>
              </thead>
              <tbody className="tabular">
                <tr className="border-t border-border">
                  <td className="py-1">1,234,567</td>
                  <td className="py-1">{formatMeasure(1234567, { format: 'currency' })}</td>
                </tr>
                <tr className="border-t border-border">
                  <td className="py-1">98.6%</td>
                  <td className="py-1">{formatMeasure(0.986, { format: 'percent' })}</td>
                </tr>
                <tr className="border-t border-border">
                  <td className="py-1">{formatNumber(42)}</td>
                  <td className="py-1">{formatDate('2025-01-01T00:00:00Z', locale, 'medium')}</td>
                </tr>
              </tbody>
            </table>
          </section>

          {/* Buttons */}
          <section aria-label={t('styleguide.buttons')} className="flex flex-col gap-2">
            <h2 className="text-sm font-semibold">{t('styleguide.buttons')}</h2>
            <div className="flex flex-wrap items-center gap-2">
              <Button>Default</Button>
              <Button variant="secondary">Secondary</Button>
              <Button variant="outline">Outline</Button>
              <Button variant="ghost">Ghost</Button>
              <Button variant="destructive">Destructive</Button>
              <Button variant="link">Link</Button>
              <Button size="sm">Small</Button>
              <Button size="lg">Large</Button>
              <Button disabled>Disabled</Button>
              <Badge>Badge</Badge>
              <Badge variant="success">Success</Badge>
              <Badge variant="warning">Warning</Badge>
              <Badge variant="danger">Danger</Badge>
              <Badge variant="info">Info</Badge>
            </div>
          </section>

          {/* Inputs + form kit */}
          <section aria-label={t('styleguide.inputs')} className="flex flex-col gap-3">
            <h2 className="text-sm font-semibold">{t('styleguide.inputs')} · {t('styleguide.formKit')}</h2>
            <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="sg-input">{t('styleguide.inputs')}</Label>
                <Input id="sg-input" placeholder="Placeholder" />
              </div>
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="sg-select">{t('styleguide.inputs')}</Label>
                <Select defaultValue="a">
                  <SelectTrigger id="sg-select">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="a">Option A</SelectItem>
                    <SelectItem value="b">Option B</SelectItem>
                  </SelectContent>
                </Select>
              </div>
              <div className="flex items-center gap-2">
                <Switch id="sg-switch" />
                <Label htmlFor="sg-switch">Switch</Label>
              </div>
              <div className="flex items-center gap-2">
                <Switch id="sg-switch-on" defaultChecked />
                <Label htmlFor="sg-switch-on">Switch on</Label>
              </div>
            </div>

            <Form
              schema={demoSchema}
              defaultValues={{ name: '', email: '' }}
              onSubmit={(values) => {
                toast.success(t('styleguide.demoFormSubmitted', { name: values.name }))
              }}
              className="flex flex-col gap-3 rounded-md border border-border p-3"
            >
              <TextField name="name" label={t('styleguide.demoFormName')} hint={t('styleguide.demoFormNameHint')} />
              <TextField name="email" label={t('styleguide.demoFormEmail')} type="email" />
              <Button type="submit" size="sm" className="self-start">
                {t('styleguide.demoFormSubmit')}
              </Button>
            </Form>
          </section>

          {/* Overlays */}
          <section aria-label={t('styleguide.overlays')} className="flex flex-wrap items-center gap-2">
            <h2 className="text-sm font-semibold">{t('styleguide.overlays')}</h2>
            <div className="flex w-full flex-wrap gap-2">
              <Button variant="outline" size="sm" onClick={() => setDialogOpen(true)}>
                {t('styleguide.openDialog')}
              </Button>
              <Popover>
                <PopoverTrigger asChild>
                  <Button variant="outline" size="sm">
                    {t('styleguide.openPopover')}
                  </Button>
                </PopoverTrigger>
                <PopoverContent>{t('styleguide.popoverContent')}</PopoverContent>
              </Popover>
              <Tooltip>
                <TooltipTrigger asChild>
                  <Button variant="outline" size="sm">
                    <Info aria-hidden /> Tooltip
                  </Button>
                </TooltipTrigger>
                <TooltipContent>{t('app.tagline')}</TooltipContent>
              </Tooltip>
              <Tabs defaultValue="one">
                <TabsList>
                  <TabsTrigger value="one">One</TabsTrigger>
                  <TabsTrigger value="two">Two</TabsTrigger>
                </TabsList>
                <TabsContent value="one">
                  <p className="text-2xs text-fg-muted">Tab one content</p>
                </TabsContent>
                <TabsContent value="two">
                  <p className="text-2xs text-fg-muted">Tab two content</p>
                </TabsContent>
              </Tabs>
            </div>
          </section>

          {/* Feedback */}
          <section aria-label={t('styleguide.feedback')} className="flex flex-col gap-2">
            <h2 className="text-sm font-semibold">{t('styleguide.feedback')}</h2>
            <div className="flex flex-wrap gap-2">
              <Button
                variant="outline"
                size="sm"
                onClick={() => toast.success(t('styleguide.toastBody'))}
              >
                {t('styleguide.showToast')} (success)
              </Button>
              <Button
                variant="outline"
                size="sm"
                onClick={() => toast.error(t('styleguide.toastBody'))}
              >
                {t('styleguide.showToast')} (error)
              </Button>
            </div>
            <p className="text-2xs text-fg-muted">{t('styleguide.skeletonNote')}</p>
            <div className="flex flex-col gap-2 rounded-md border border-border p-3">
              <Skeleton className="h-4 w-1/3" />
              <Skeleton className="h-24 w-full" />
              <div className="flex gap-2">
                <Skeleton className="h-8 w-24" />
                <Skeleton className="h-8 w-24" />
                <Skeleton className="h-8 w-24" />
              </div>
            </div>
          </section>

          {/* Data states */}
          <section aria-label={t('styleguide.states')} className="grid grid-cols-1 gap-3 md:grid-cols-2">
            <div className="flex flex-col gap-2">
              <h2 className="text-sm font-semibold">{t('styleguide.emptyState')}</h2>
              <EmptyState
                icon={Inbox}
                title={t('states.emptyTitle')}
                description={t('home.emptyDashboards')}
              />
            </div>
            <div className="flex flex-col gap-2">
              <h2 className="text-sm font-semibold">{t('styleguide.errorState')}</h2>
              <ErrorState
                title={t('states.errorTitle')}
                requestId="8b902f7aebec/PZZraSYuvq-000001"
              />
            </div>
          </section>
        </div>
      </div>

      <Dialog open={dialogOpen} onOpenChange={setDialogOpen}>
        <DialogContent aria-describedby="sg-dialog-desc">
          <DialogHeader>
            <DialogTitle>{t('styleguide.dialogTitle')}</DialogTitle>
            <DialogDescription id="sg-dialog-desc">{t('styleguide.dialogBody')}</DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button size="sm" onClick={() => setDialogOpen(false)}>
              {t('common.close')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Icon legend for states */}
      <div className="flex items-center gap-3 text-2xs text-fg-subtle">
        <AlertTriangle className="size-3" aria-hidden /> warning
        <Database className="size-3" aria-hidden /> data
        <Info className="size-3" aria-hidden /> info
      </div>
    </div>
  )
}
