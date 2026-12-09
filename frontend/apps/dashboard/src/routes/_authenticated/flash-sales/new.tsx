import { createFileRoute } from '@tanstack/react-router'
import { FlashSaleFormPage } from '@/features/flash-sales/components/flash-sale-form-page'

export const Route = createFileRoute('/_authenticated/flash-sales/new')({
  component: CreateFlashSaleRoute,
})

// eslint-disable-next-line react-refresh/only-export-components
function CreateFlashSaleRoute() {
  return <FlashSaleFormPage />
}
