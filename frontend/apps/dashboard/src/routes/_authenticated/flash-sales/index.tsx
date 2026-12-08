import { createFileRoute } from '@tanstack/react-router'
import { FlashSales } from '@/features/flash-sales'

export const Route = createFileRoute('/_authenticated/flash-sales/')({
  component: FlashSales,
})
