import { useState } from 'react'
import { useNavigate } from '@tanstack/react-router'
import {
  Plus,
  Edit2,
  Trash2,
  RefreshCw,
  Ban,
  Zap,
  Calendar,
} from 'lucide-react'
import { toast } from 'sonner'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { DashboardHeader } from '@/components/layout/dashboard-header'
import { Main } from '@/components/layout/main'
import { useFlashSales, useFlashSaleMutations } from './hooks/use-flash-sales'
import type { FlashSale, FlashSaleStatus } from './types'

const STATUS_FILTERS: Array<{ value: FlashSaleStatus | 'all'; label: string }> =
  [
    { value: 'all', label: 'All' },
    { value: 'active', label: 'Active' },
    { value: 'scheduled', label: 'Scheduled' },
    { value: 'ended', label: 'Ended' },
    { value: 'cancelled', label: 'Cancelled' },
  ]

function formatWindowDate(iso: string): string {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return '—'
  return date.toLocaleString('en-US', {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  })
}

function getStatusBadge(status: FlashSaleStatus) {
  switch (status) {
    case 'active':
      return (
        <Badge className='bg-emerald-600 text-white hover:bg-emerald-600'>
          Active
        </Badge>
      )
    case 'scheduled':
      return (
        <Badge variant='secondary' className='text-sky-700 dark:text-sky-300'>
          Scheduled
        </Badge>
      )
    case 'ended':
      return <Badge variant='outline'>Ended</Badge>
    case 'cancelled':
      return <Badge variant='destructive'>Cancelled</Badge>
    default:
      return <Badge variant='outline'>{status}</Badge>
  }
}

export function FlashSales() {
  const navigate = useNavigate()
  const [page, setPage] = useState(1)
  const [statusFilter, setStatusFilter] = useState<FlashSaleStatus | 'all'>(
    'all'
  )
  const [saleToCancel, setSaleToCancel] = useState<FlashSale | null>(null)
  const [saleToDelete, setSaleToDelete] = useState<FlashSale | null>(null)
  const [resyncingUuid, setResyncingUuid] = useState<string | null>(null)

  const { data, isLoading } = useFlashSales({
    page,
    limit: 10,
    status: statusFilter,
  })

  const { updateFlashSale, resyncFlashSale, deleteFlashSale } =
    useFlashSaleMutations()

  const campaigns = data?.data ?? []
  const pagination = data?.pagination

  const handleOpenCreate = () => {
    navigate({ to: '/flash-sales/new' })
  }

  const handleOpenEdit = (sale: FlashSale) => {
    navigate({ to: '/flash-sales/$uuid', params: { uuid: sale.uuid } })
  }

  const handleResync = async (sale: FlashSale) => {
    setResyncingUuid(sale.uuid)
    try {
      await resyncFlashSale.mutateAsync(sale.uuid)
      toast.success(`Redis counters resynced for "${sale.title}"`)
    } catch (err: unknown) {
      const msg =
        err instanceof Error ? err.message : 'Failed to resync Redis counters'
      toast.error(msg)
    } finally {
      setResyncingUuid(null)
    }
  }

  const handleConfirmCancel = async () => {
    if (!saleToCancel) return
    try {
      await updateFlashSale.mutateAsync({
        uuid: saleToCancel.uuid,
        payload: { action: 'cancel' },
      })
      toast.success(`Flash sale "${saleToCancel.title}" cancelled`)
      setSaleToCancel(null)
    } catch (err: unknown) {
      const msg =
        err instanceof Error ? err.message : 'Failed to cancel flash sale'
      toast.error(msg)
    }
  }

  const handleConfirmDelete = async () => {
    if (!saleToDelete) return
    try {
      await deleteFlashSale.mutateAsync(saleToDelete.uuid)
      toast.success(`Flash sale "${saleToDelete.title}" deleted`)
      setSaleToDelete(null)
    } catch (err: unknown) {
      const msg =
        err instanceof Error ? err.message : 'Failed to delete flash sale'
      toast.error(msg)
    }
  }

  return (
    <>
      <DashboardHeader fixed />

      <Main className='flex flex-1 flex-col gap-4 sm:gap-6'>
        <div className='flex flex-wrap items-end justify-between gap-2'>
          <div>
            <h2 className='text-2xl font-bold tracking-tight'>Flash Sales</h2>
            <p className='text-muted-foreground'>
              Schedule high-concurrency flash campaigns, monitor live slot
              progress, and resync Redis counters.
            </p>
          </div>
          <Button onClick={handleOpenCreate} className='gap-2'>
            <Plus className='size-4' /> Create Flash Sale
          </Button>
        </div>

        {/* Status Filter Bar */}
        <div className='flex flex-wrap items-center gap-2'>
          {STATUS_FILTERS.map((filter) => (
            <Button
              key={filter.value}
              type='button'
              size='sm'
              variant={statusFilter === filter.value ? 'default' : 'outline'}
              onClick={() => {
                setStatusFilter(filter.value)
                setPage(1)
              }}
            >
              {filter.label}
            </Button>
          ))}
        </div>

        {/* Campaigns Table */}
        <div className='rounded-md border bg-card'>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Campaign</TableHead>
                <TableHead>Window</TableHead>
                <TableHead>Sold / Quota</TableHead>
                <TableHead>Status</TableHead>
                <TableHead className='text-right'>Actions</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {isLoading ? (
                <TableRow>
                  <TableCell
                    colSpan={5}
                    className='h-32 text-center text-muted-foreground'
                  >
                    Loading flash sales...
                  </TableCell>
                </TableRow>
              ) : campaigns.length === 0 ? (
                <TableRow>
                  <TableCell
                    colSpan={5}
                    className='h-32 text-center text-muted-foreground'
                  >
                    No flash sale campaigns found.
                  </TableCell>
                </TableRow>
              ) : (
                campaigns.map((sale) => {
                  const totalQuota = (sale.items ?? []).reduce(
                    (acc, item) => acc + item.quota,
                    0
                  )
                  const totalSold = (sale.items ?? []).reduce((acc, item) => {
                    const sold =
                      typeof item.remaining === 'number'
                        ? Math.max(0, item.quota - item.remaining)
                        : (item.sold_count ?? 0)
                    return acc + sold
                  }, 0)
                  const totalRemaining = Math.max(0, totalQuota - totalSold)
                  const progressPct =
                    totalQuota > 0
                      ? Math.min(
                          100,
                          Math.round((totalSold / totalQuota) * 100)
                        )
                      : 0

                  const canEdit = sale.status === 'scheduled'
                  const canResync =
                    sale.status === 'scheduled' || sale.status === 'active'
                  const canCancel =
                    sale.status === 'scheduled' || sale.status === 'active'
                  const canDelete =
                    sale.status === 'scheduled' && totalSold === 0
                  const itemSummary = `${sale.items?.length ?? 0} ${
                    (sale.items?.length ?? 0) === 1 ? 'item' : 'items'
                  }${
                    sale.items?.[0]?.product_name
                      ? ` · ${sale.items[0].product_name}${
                          sale.items.length > 1
                            ? ` +${sale.items.length - 1} more`
                            : ''
                        }`
                      : ''
                  }`

                  return (
                    <TableRow key={sale.uuid}>
                      <TableCell className='max-w-[280px]'>
                        <div className='flex items-start gap-2'>
                          <Zap className='mt-0.5 size-4 shrink-0 text-amber-500' />
                          <div className='min-w-0 flex-1'>
                            <div
                              className='truncate font-semibold'
                              title={sale.title}
                            >
                              {sale.title}
                            </div>
                            <div
                              className='truncate text-xs text-muted-foreground'
                              title={itemSummary}
                            >
                              {itemSummary}
                            </div>
                          </div>
                        </div>
                      </TableCell>

                      <TableCell className='text-xs text-muted-foreground'>
                        <div className='flex items-center gap-1.5'>
                          <Calendar className='size-3.5 shrink-0' />
                          <span>{formatWindowDate(sale.starts_at)}</span>
                        </div>
                        <div className='mt-0.5 pl-5'>
                          → {formatWindowDate(sale.ends_at)}
                        </div>
                      </TableCell>

                      <TableCell className='min-w-[180px]'>
                        <div className='mb-1 flex items-center justify-between text-xs'>
                          <span className='font-semibold'>
                            {totalSold} / {totalQuota} sold
                          </span>
                          <span className='text-muted-foreground'>
                            {totalRemaining} left
                          </span>
                        </div>
                        <div className='h-2 w-full overflow-hidden rounded-full bg-muted'>
                          <div
                            className='h-full rounded-full bg-amber-500 transition-all'
                            style={{ width: `${progressPct}%` }}
                          />
                        </div>
                      </TableCell>

                      <TableCell>{getStatusBadge(sale.status)}</TableCell>

                      <TableCell className='text-right'>
                        <div className='flex items-center justify-end gap-1'>
                          <Button
                            type='button'
                            variant='ghost'
                            size='icon'
                            disabled={!canEdit}
                            onClick={() => handleOpenEdit(sale)}
                            title={
                              canEdit
                                ? 'Edit scheduled campaign'
                                : 'Only scheduled campaigns can be edited'
                            }
                          >
                            <Edit2 className='size-4' />
                          </Button>

                          <Button
                            type='button'
                            variant='ghost'
                            size='icon'
                            disabled={!canResync || resyncingUuid === sale.uuid}
                            onClick={() => handleResync(sale)}
                            title={
                              canResync
                                ? 'Sync remaining stock'
                                : 'Resync unavailable for ended/cancelled campaigns'
                            }
                          >
                            <RefreshCw
                              className={`size-4 ${resyncingUuid === sale.uuid ? 'animate-spin' : ''}`}
                            />
                          </Button>

                          <Button
                            type='button'
                            variant='ghost'
                            size='icon'
                            disabled={!canCancel}
                            onClick={() => setSaleToCancel(sale)}
                            title={
                              canCancel
                                ? 'Cancel campaign'
                                : 'Campaign is already ended or cancelled'
                            }
                          >
                            <Ban className='size-4 text-amber-600' />
                          </Button>

                          <Button
                            type='button'
                            variant='ghost'
                            size='icon'
                            disabled={!canDelete}
                            onClick={() => setSaleToDelete(sale)}
                            title={
                              canDelete
                                ? 'Delete scheduled campaign'
                                : 'Only scheduled campaigns with zero sales can be deleted'
                            }
                          >
                            <Trash2 className='size-4 text-destructive' />
                          </Button>
                        </div>
                      </TableCell>
                    </TableRow>
                  )
                })
              )}
            </TableBody>
          </Table>
        </div>

        {/* Pagination */}
        {pagination && (pagination.total_pages ?? 1) > 1 && (
          <div className='flex items-center justify-between text-sm text-muted-foreground'>
            <span>
              Page {pagination.page ?? page} of {pagination.total_pages} (
              {pagination.total_records ?? campaigns.length} campaigns)
            </span>
            <div className='flex items-center gap-2'>
              <Button
                type='button'
                variant='outline'
                size='sm'
                disabled={!pagination.has_prev || page <= 1}
                onClick={() => setPage((p) => Math.max(1, p - 1))}
              >
                Previous
              </Button>
              <Button
                type='button'
                variant='outline'
                size='sm'
                disabled={!pagination.has_next}
                onClick={() => setPage((p) => p + 1)}
              >
                Next
              </Button>
            </div>
          </div>
        )}
      </Main>

      <ConfirmDialog
        open={Boolean(saleToCancel)}
        onOpenChange={(open) => {
          if (!open) setSaleToCancel(null)
        }}
        title='Cancel Flash Sale Campaign?'
        desc={
          <span>
            Cancel <strong>{saleToCancel?.title}</strong>? Active items will be
            removed from flash pricing immediately while in-flight orders still
            release cleanly.
          </span>
        }
        confirmText='Cancel Campaign'
        destructive
        isLoading={updateFlashSale.isPending}
        handleConfirm={handleConfirmCancel}
      />

      <ConfirmDialog
        open={Boolean(saleToDelete)}
        onOpenChange={(open) => {
          if (!open) setSaleToDelete(null)
        }}
        title='Delete Flash Sale Campaign?'
        desc={
          <span>
            Permanently delete scheduled campaign{' '}
            <strong>{saleToDelete?.title}</strong>? This action cannot be
            undone.
          </span>
        }
        confirmText='Delete'
        destructive
        isLoading={deleteFlashSale.isPending}
        handleConfirm={handleConfirmDelete}
      />
    </>
  )
}
