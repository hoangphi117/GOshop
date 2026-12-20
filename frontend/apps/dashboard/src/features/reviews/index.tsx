import { useState } from 'react'
import {
  Star,
  Search as SearchIcon,
  MessageSquare,
  MessageSquareReply,
  Eye,
  EyeOff,
  AlertTriangle,
  Trash2,
  ArrowUpDown,
  CheckCircle2,
  RotateCcw,
  Image as ImageIcon,
  MoreHorizontal,
} from 'lucide-react'
import { toast } from 'sonner'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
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
import { ReviewDetailModal } from './components/review-detail-modal'
import { ReviewReplyDialog } from './components/review-reply-dialog'
import { ReviewReportsDialog } from './components/review-reports-dialog'
import { useAdminReviews, useReviewMutations } from './hooks/use-reviews'
import type { AdminReview, ReviewStatus } from './types'

export function Reviews() {
  const [page, setPage] = useState(1)
  const [searchTerm, setSearchTerm] = useState('')
  const [activeSearch, setActiveSearch] = useState('')
  const [selectedStatus, setSelectedStatus] = useState<string>('all')
  const [selectedRating, setSelectedRating] = useState<string>('all')
  const [selectedSort, setSelectedSort] = useState<'desc' | 'asc'>('desc')

  // Modals state
  const [detailReview, setDetailReview] = useState<AdminReview | null>(null)
  const [detailModalOpen, setDetailModalOpen] = useState(false)

  const [replyReview, setReplyReview] = useState<AdminReview | null>(null)
  const [replyDialogOpen, setReplyDialogOpen] = useState(false)

  const [reportsReview, setReportsReview] = useState<AdminReview | null>(null)
  const [reportsDialogOpen, setReportsDialogOpen] = useState(false)

  const [deleteReview, setDeleteReview] = useState<AdminReview | null>(null)
  const [deleteConfirmOpen, setDeleteConfirmOpen] = useState(false)

  const statusParam =
    selectedStatus === 'all'
      ? undefined
      : (parseInt(selectedStatus, 10) as ReviewStatus)

  const ratingParam =
    selectedRating === 'all'
      ? undefined
      : (parseInt(selectedRating, 10) as 1 | 2 | 3 | 4 | 5)

  const { data, isLoading, refetch } = useAdminReviews({
    page,
    limit: 10,
    search: activeSearch || undefined,
    status: statusParam,
    rating: ratingParam,
    sort: selectedSort,
  })

  const { updateStatus, forceDeleteReview } = useReviewMutations()

  const reviews = (data?.data as AdminReview[]) || []
  const pagination = data?.pagination

  const handleSearchSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    setActiveSearch(searchTerm)
    setPage(1)
  }

  const handleResetFilters = () => {
    setSearchTerm('')
    setActiveSearch('')
    setSelectedStatus('all')
    setSelectedRating('all')
    setSelectedSort('desc')
    setPage(1)
  }

  const handleToggleStatus = async (review: AdminReview) => {
    const nextStatus: ReviewStatus = review.status === 1 ? 2 : 1
    try {
      await updateStatus.mutateAsync({
        uuid: review.uuid,
        status: nextStatus,
      })
      toast.success(
        `Review marked as ${nextStatus === 1 ? 'Visible' : 'Hidden'}`
      )
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : 'Failed to update status'
      toast.error(msg)
    }
  }

  const handleConfirmDelete = async () => {
    if (!deleteReview?.uuid) return
    try {
      await forceDeleteReview.mutateAsync(deleteReview.uuid)
      toast.success('Review permanently deleted')
      setDeleteConfirmOpen(false)
      setDeleteReview(null)
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : 'Failed to delete review'
      toast.error(msg)
    }
  }

  const getStatusBadge = (status: ReviewStatus) => {
    switch (status) {
      case 1:
        return (
          <Badge
            variant='outline'
            className='border-emerald-300 bg-emerald-50 text-sm text-emerald-700 dark:bg-emerald-950 dark:text-emerald-300'
          >
            Visible
          </Badge>
        )
      case 2:
        return (
          <Badge
            variant='outline'
            className='border-zinc-300 bg-zinc-100 text-sm text-zinc-700 dark:bg-zinc-800 dark:text-zinc-300'
          >
            Hidden
          </Badge>
        )
      case 3:
        return (
          <Badge
            variant='destructive'
            className='flex items-center gap-1 text-sm'
          >
            <AlertTriangle className='h-3 w-3' />
            Reported
          </Badge>
        )
      default:
        return <Badge variant='secondary'>Unknown</Badge>
    }
  }

  const formatDate = (dateStr: string) => {
    try {
      return new Date(dateStr).toLocaleDateString('en-US', {
        month: 'short',
        day: 'numeric',
        year: 'numeric',
      })
    } catch {
      return dateStr
    }
  }

  return (
    <>
      <DashboardHeader fixed />

      <Main className='space-y-6'>
        {/* Page Title */}
        <div className='flex flex-col items-start justify-between gap-4 sm:flex-row sm:items-center'>
          <div>
            <h1 className='text-2xl font-bold tracking-tight'>
              Customer Reviews & Moderation
            </h1>
            <p className='text-sm text-muted-foreground'>
              Monitor, moderate customer reviews, respond with store replies,
              and investigate flagged content.
            </p>
          </div>
        </div>

        {/* Filters and Search Bar */}
        <div className='flex flex-col items-stretch justify-between gap-3 rounded-lg border bg-card p-3 shadow-sm md:flex-row md:items-center'>
          <form
            onSubmit={handleSearchSubmit}
            className='flex max-w-md flex-1 gap-2'
          >
            <div className='relative flex-1'>
              <SearchIcon className='absolute top-2.5 left-2.5 h-4 w-4 text-muted-foreground' />
              <Input
                type='text'
                placeholder='Search reviews by keyword, user, or product...'
                value={searchTerm}
                onChange={(e) => setSearchTerm(e.target.value)}
                className='h-9 pl-9'
              />
            </div>
            <Button type='submit' size='sm' className='h-9'>
              Search
            </Button>
          </form>

          <div className='flex flex-wrap items-center gap-2'>
            {/* Status Filter */}
            <Select
              value={selectedStatus}
              onValueChange={(val) => {
                setSelectedStatus(val)
                setPage(1)
              }}
            >
              <SelectTrigger className='h-9 w-[130px] text-xs'>
                <SelectValue placeholder='Status' />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value='all'>All Statuses</SelectItem>
                <SelectItem value='1'>Visible Only</SelectItem>
                <SelectItem value='2'>Hidden Only</SelectItem>
                <SelectItem value='3'>Reported Only</SelectItem>
              </SelectContent>
            </Select>

            {/* Rating Filter */}
            <Select
              value={selectedRating}
              onValueChange={(val) => {
                setSelectedRating(val)
                setPage(1)
              }}
            >
              <SelectTrigger className='h-9 w-[120px] text-xs'>
                <SelectValue placeholder='Rating' />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value='all'>All Stars</SelectItem>
                <SelectItem value='5'>★★★★★ (5)</SelectItem>
                <SelectItem value='4'>★★★★☆ (4)</SelectItem>
                <SelectItem value='3'>★★★☆☆ (3)</SelectItem>
                <SelectItem value='2'>★★☆☆☆ (2)</SelectItem>
                <SelectItem value='1'>★☆☆☆☆ (1)</SelectItem>
              </SelectContent>
            </Select>

            {/* Sort Order */}
            <Button
              variant='outline'
              size='sm'
              className='flex h-9 items-center gap-1 text-xs'
              onClick={() => {
                setSelectedSort((prev) => (prev === 'desc' ? 'asc' : 'desc'))
                setPage(1)
              }}
            >
              <ArrowUpDown className='h-3.5 w-3.5' />
              {selectedSort === 'desc' ? 'Newest First' : 'Oldest First'}
            </Button>

            {/* Reset */}
            {(activeSearch ||
              selectedStatus !== 'all' ||
              selectedRating !== 'all') && (
              <Button
                variant='ghost'
                size='sm'
                className='h-9 text-xs text-muted-foreground'
                onClick={handleResetFilters}
              >
                <RotateCcw className='mr-1 h-3.5 w-3.5' /> Reset
              </Button>
            )}
          </div>
        </div>

        {/* Reviews Data Table */}
        <div className='overflow-hidden rounded-lg border bg-card shadow-sm'>
          <Table>
            <TableHeader>
              <TableRow className='bg-muted/40'>
                <TableHead className='w-[180px]'>Customer</TableHead>
                <TableHead className='w-[200px]'>Product</TableHead>
                <TableHead className='w-[100px]'>Rating</TableHead>
                <TableHead>Review Content</TableHead>
                <TableHead className='w-[100px] text-center'>Status</TableHead>
                <TableHead className='w-[110px] text-center'>
                  Store Reply
                </TableHead>
                <TableHead className='w-[110px]'>Date</TableHead>
                <TableHead className='w-[80px] text-right'>Actions</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {isLoading ? (
                <TableRow>
                  <TableCell
                    colSpan={8}
                    className='py-10 text-center text-sm text-muted-foreground'
                  >
                    Loading reviews data...
                  </TableCell>
                </TableRow>
              ) : reviews.length === 0 ? (
                <TableRow>
                  <TableCell
                    colSpan={8}
                    className='py-12 text-center text-muted-foreground'
                  >
                    <div className='flex flex-col items-center justify-center space-y-2'>
                      <MessageSquare className='h-8 w-8 text-muted-foreground/60' />
                      <p className='text-sm font-medium'>No reviews found</p>
                      <p className='text-xs'>
                        Try adjusting your filters or search query.
                      </p>
                    </div>
                  </TableCell>
                </TableRow>
              ) : (
                reviews.map((r) => (
                  <TableRow
                    key={r.uuid}
                    className='transition hover:bg-muted/30'
                  >
                    {/* Customer */}
                    <TableCell>
                      <div className='space-y-0.5'>
                        <div className='max-w-[160px] truncate text-xs font-medium text-foreground'>
                          {r.reviewer_name}
                        </div>
                        <div className='max-w-[160px] truncate text-sm text-muted-foreground'>
                          {r.reviewer_email}
                        </div>
                      </div>
                    </TableCell>

                    {/* Product */}
                    <TableCell>
                      <div className='line-clamp-2 max-w-[180px] text-xs font-medium text-foreground'>
                        {r.product_name}
                      </div>
                    </TableCell>

                    {/* Rating */}
                    <TableCell>
                      <div className='flex items-center gap-1'>
                        <Star className='h-3.5 w-3.5 fill-amber-500 text-amber-500' />
                        <span className='text-xs font-bold'>{r.rating}</span>
                        <span className='text-[10px] text-muted-foreground'>
                          /5
                        </span>
                      </div>
                    </TableCell>

                    {/* Review Content & Media */}
                    <TableCell>
                      <div className='max-w-[340px] space-y-1'>
                        {r.title && (
                          <div className='line-clamp-1 text-xs font-semibold text-foreground'>
                            {r.title}
                          </div>
                        )}
                        {r.comment && (
                          <div className='line-clamp-2 text-xs text-muted-foreground'>
                            {r.comment}
                          </div>
                        )}

                        <div className='flex items-center gap-2 pt-0.5'>
                          {r.images && r.images.length > 0 && (
                            <Badge
                              variant='outline'
                              className='h-4 gap-1 px-1 py-0 text-[10px] text-muted-foreground'
                            >
                              <ImageIcon className='h-2.5 w-2.5' />
                              {r.images.length}
                            </Badge>
                          )}
                          {r.report_count > 0 && (
                            <button
                              type='button'
                              onClick={() => {
                                setReportsReview(r)
                                setReportsDialogOpen(true)
                              }}
                              className='inline-flex items-center gap-1 text-[10px] font-bold text-destructive hover:underline'
                            >
                              <AlertTriangle className='h-3 w-3' />
                              {r.report_count} reports
                            </button>
                          )}
                        </div>
                      </div>
                    </TableCell>

                    {/* Status Badge */}
                    <TableCell className='text-center'>
                      {getStatusBadge(r.status)}
                    </TableCell>

                    {/* Store Reply status */}
                    <TableCell className='text-center'>
                      {r.reply ? (
                        <Badge
                          variant='secondary'
                          className='inline-flex items-center gap-1 border-blue-200 bg-blue-50 text-[10px] text-blue-700 dark:bg-blue-950 dark:text-blue-300'
                        >
                          <CheckCircle2 className='h-2.5 w-2.5' />
                          Replied
                        </Badge>
                      ) : (
                        <span className='text-sm text-muted-foreground italic'>
                          No reply
                        </span>
                      )}
                    </TableCell>

                    {/* Date */}
                    <TableCell className='text-xs whitespace-nowrap text-muted-foreground'>
                      {formatDate(r.created_at)}
                    </TableCell>

                    {/* Actions Menu */}
                    <TableCell className='text-right'>
                      <DropdownMenu>
                        <DropdownMenuTrigger asChild>
                          <Button
                            variant='ghost'
                            size='sm'
                            className='h-8 w-8 p-0'
                          >
                            <MoreHorizontal className='h-4 w-4' />
                          </Button>
                        </DropdownMenuTrigger>
                        <DropdownMenuContent
                          align='end'
                          className='w-44 text-xs'
                        >
                          <DropdownMenuItem
                            onClick={() => {
                              setDetailReview(r)
                              setDetailModalOpen(true)
                            }}
                          >
                            <Eye className='mr-2 h-3.5 w-3.5' />
                            View Details
                          </DropdownMenuItem>

                          <DropdownMenuItem
                            onClick={() => {
                              setReplyReview(r)
                              setReplyDialogOpen(true)
                            }}
                          >
                            <MessageSquareReply className='mr-2 h-3.5 w-3.5 text-primary' />
                            {r.reply ? 'Edit Reply' : 'Post Reply'}
                          </DropdownMenuItem>

                          <DropdownMenuItem
                            onClick={() => handleToggleStatus(r)}
                          >
                            {r.status === 1 ? (
                              <>
                                <EyeOff className='mr-2 h-3.5 w-3.5' />
                                Hide Review
                              </>
                            ) : (
                              <>
                                <Eye className='mr-2 h-3.5 w-3.5 text-emerald-600' />
                                Show Review
                              </>
                            )}
                          </DropdownMenuItem>

                          {r.report_count > 0 && (
                            <DropdownMenuItem
                              onClick={() => {
                                setReportsReview(r)
                                setReportsDialogOpen(true)
                              }}
                              className='text-destructive focus:text-destructive'
                            >
                              <AlertTriangle className='mr-2 h-3.5 w-3.5' />
                              View Reports ({r.report_count})
                            </DropdownMenuItem>
                          )}

                          <DropdownMenuSeparator />

                          <DropdownMenuItem
                            onClick={() => {
                              setDeleteReview(r)
                              setDeleteConfirmOpen(true)
                            }}
                            className='text-destructive focus:text-destructive'
                          >
                            <Trash2 className='mr-2 h-3.5 w-3.5' />
                            Force Delete
                          </DropdownMenuItem>
                        </DropdownMenuContent>
                      </DropdownMenu>
                    </TableCell>
                  </TableRow>
                ))
              )}
            </TableBody>
          </Table>

          {/* Pagination */}
          {pagination && (pagination.total_pages ?? 1) > 1 && (
            <div className='flex items-center justify-between border-t bg-muted/20 px-4 py-3 text-xs text-muted-foreground'>
              <div>
                Showing page{' '}
                <span className='font-medium text-foreground'>{page}</span> of{' '}
                <span className='font-medium text-foreground'>
                  {pagination.total_pages}
                </span>{' '}
                ({pagination.total_records ?? 0} total reviews)
              </div>
              <div className='flex items-center gap-2'>
                <Button
                  variant='outline'
                  size='sm'
                  className='h-7 text-xs'
                  onClick={() => setPage((p) => Math.max(p - 1, 1))}
                  disabled={page <= 1}
                >
                  Previous
                </Button>
                <Button
                  variant='outline'
                  size='sm'
                  className='h-7 text-xs'
                  onClick={() =>
                    setPage((p) => Math.min(p + 1, pagination.total_pages ?? 1))
                  }
                  disabled={page >= (pagination.total_pages ?? 1)}
                >
                  Next
                </Button>
              </div>
            </div>
          )}
        </div>
      </Main>

      {/* Review Detail Modal */}
      <ReviewDetailModal
        open={detailModalOpen}
        onOpenChange={setDetailModalOpen}
        review={detailReview}
        onOpenReply={(r) => {
          setReplyReview(r)
          setReplyDialogOpen(true)
        }}
        onOpenReports={(r) => {
          setReportsReview(r)
          setReportsDialogOpen(true)
        }}
      />

      {/* Reply Dialog */}
      <ReviewReplyDialog
        open={replyDialogOpen}
        onOpenChange={setReplyDialogOpen}
        review={replyReview}
      />

      {/* Reports Investigation Dialog */}
      <ReviewReportsDialog
        open={reportsDialogOpen}
        onOpenChange={setReportsDialogOpen}
        review={reportsReview}
        onRefresh={refetch}
      />

      {/* Permanent Delete Confirmation Dialog */}
      <ConfirmDialog
        open={deleteConfirmOpen}
        onOpenChange={setDeleteConfirmOpen}
        title='Permanently Delete Review'
        desc={`Are you sure you want to permanently delete the review by "${deleteReview?.reviewer_name}"? This will delete the review and all uploaded media files.`}
        confirmText='Delete'
        destructive
        handleConfirm={handleConfirmDelete}
        isLoading={forceDeleteReview.isPending}
      />
    </>
  )
}
