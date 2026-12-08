import { useEffect } from 'react'
import {
  useFieldArray,
  useForm,
  useWatch,
  type Control,
  type UseFormSetValue,
} from 'react-hook-form'
import { z } from 'zod'
import { zodResolver } from '@hookform/resolvers/zod'
import { Plus, Trash2, AlertTriangle } from 'lucide-react'
import { toast } from 'sonner'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Button } from '@/components/ui/button'
import { useProduct, useProducts } from '@/features/products/hooks/use-products'
import type { Product } from '@/features/products/types'
import { useFlashSaleMutations } from '../hooks/use-flash-sales'
import type { FlashSale } from '../types'

const ALL_VARIANTS_VALUE = '__ALL__'

const flashSaleItemSchema = z.object({
  product_uuid: z.string().min(1, 'Please select a product'),
  variant_uuid: z.string(),
  sale_price: z.number().gt(0, 'Sale price must be greater than 0'),
  quota: z
    .number()
    .int('Quota must be a whole number')
    .min(1, 'Quota must be at least 1'),
  per_user_limit: z
    .number()
    .int('Per-user limit must be a whole number')
    .min(1, 'Per-user limit must be at least 1'),
})

const flashSaleSchema = z
  .object({
    title: z
      .string()
      .trim()
      .min(2, 'Campaign title must be at least 2 characters')
      .max(200, 'Campaign title cannot exceed 200 characters'),
    starts_at: z.string().min(1, 'Please select a start date & time'),
    ends_at: z.string().min(1, 'Please select an end date & time'),
    items: z
      .array(flashSaleItemSchema)
      .min(1, 'Add at least one item to the flash sale'),
  })
  .refine(
    (data) => {
      const start = new Date(data.starts_at).getTime()
      const end = new Date(data.ends_at).getTime()
      return Number.isFinite(start) && Number.isFinite(end) && end > start
    },
    {
      message: 'End time must be after start time',
      path: ['ends_at'],
    }
  )

type FlashSaleFormValues = z.infer<typeof flashSaleSchema>

function toLocalDateTimeInput(iso?: string): string {
  const date = iso ? new Date(iso) : new Date()
  if (Number.isNaN(date.getTime())) return ''
  const pad = (n: number) => n.toString().padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`
}

function formatVnd(amount?: number): string {
  if (amount === undefined || !Number.isFinite(amount)) return '—'
  return new Intl.NumberFormat('vi-VN', {
    style: 'currency',
    currency: 'VND',
  }).format(amount)
}

interface FlashSaleItemRowProps {
  index: number
  control: Control<FlashSaleFormValues>
  setValue: UseFormSetValue<FlashSaleFormValues>
  products: Product[]
  canRemove: boolean
  onRemove: () => void
}

function FlashSaleItemRow({
  index,
  control,
  setValue,
  products,
  canRemove,
  onRemove,
}: FlashSaleItemRowProps) {
  const productUuid = useWatch({
    control,
    name: `items.${index}.product_uuid`,
  })
  const quota = useWatch({
    control,
    name: `items.${index}.quota`,
  })

  const { data: productDetail } = useProduct(productUuid || undefined)
  const listedProduct = products.find((p) => p.uuid === productUuid)
  const resolvedProduct = productDetail ?? listedProduct
  const variants = productDetail?.variants ?? listedProduct?.variants ?? []
  const availableStock = resolvedProduct?.stock
  const quotaExceedsStock =
    typeof availableStock === 'number' &&
    Number.isFinite(quota) &&
    quota > availableStock

  return (
    <div className='space-y-3 rounded-lg border bg-muted/20 p-3.5'>
      <div className='flex items-center justify-between gap-2'>
        <span className='text-xs font-semibold uppercase tracking-wider text-muted-foreground'>
          Item #{index + 1}
        </span>
        {canRemove && (
          <Button
            type='button'
            variant='ghost'
            size='icon'
            className='size-7 text-destructive hover:text-destructive'
            onClick={onRemove}
            title='Remove item'
          >
            <Trash2 className='size-3.5' />
          </Button>
        )}
      </div>

      <div className='grid grid-cols-1 gap-3 sm:grid-cols-2'>
        <FormField
          control={control}
          name={`items.${index}.product_uuid`}
          render={({ field }) => (
            <FormItem>
              <FormLabel>Product</FormLabel>
              <Select
                value={field.value}
                onValueChange={(val) => {
                  field.onChange(val)
                  setValue(`items.${index}.variant_uuid`, '')
                  const picked = products.find((p) => p.uuid === val)
                  if (picked?.price && picked.price > 0) {
                    setValue(
                      `items.${index}.sale_price`,
                      Math.max(1, Math.round(picked.price * 0.8))
                    )
                  }
                }}
              >
                <FormControl>
                  <SelectTrigger className='w-full'>
                    <SelectValue placeholder='Select a product' />
                  </SelectTrigger>
                </FormControl>
                <SelectContent>
                  {products.map((p) =>
                    p.uuid ? (
                      <SelectItem key={p.uuid} value={p.uuid}>
                        {p.name || p.uuid} (Stock: {p.stock ?? 0})
                      </SelectItem>
                    ) : null
                  )}
                </SelectContent>
              </Select>
              <FormMessage />
            </FormItem>
          )}
        />

        <FormField
          control={control}
          name={`items.${index}.variant_uuid`}
          render={({ field }) => (
            <FormItem>
              <FormLabel>Variant (Optional)</FormLabel>
              <Select
                disabled={!productUuid}
                value={field.value || ALL_VARIANTS_VALUE}
                onValueChange={(val) =>
                  field.onChange(val === ALL_VARIANTS_VALUE ? '' : val)
                }
              >
                <FormControl>
                  <SelectTrigger className='w-full'>
                    <SelectValue placeholder='All variants (product-wide)' />
                  </SelectTrigger>
                </FormControl>
                <SelectContent>
                  <SelectItem value={ALL_VARIANTS_VALUE}>
                    All variants (product-wide)
                  </SelectItem>
                  {variants.map((v) => (
                    <SelectItem key={v.uuid} value={v.uuid}>
                      {v.title || v.sku} — {formatVnd(v.price)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <FormMessage />
            </FormItem>
          )}
        />
      </div>

      {resolvedProduct && (
        <div className='flex flex-wrap items-center justify-between gap-2 rounded-md bg-background px-2.5 py-1.5 text-xs text-muted-foreground border'>
          <span>
            Regular price:{' '}
            <strong className='text-foreground'>
              {formatVnd(resolvedProduct.price)}
            </strong>
          </span>
          <span>
            Available stock:{' '}
            <strong
              className={
                (availableStock ?? 0) > 0
                  ? 'text-emerald-600 dark:text-emerald-400'
                  : 'text-destructive'
              }
            >
              {availableStock ?? 0}
            </strong>
          </span>
        </div>
      )}

      <div className='grid grid-cols-1 gap-3 sm:grid-cols-3'>
        <FormField
          control={control}
          name={`items.${index}.sale_price`}
          render={({ field }) => (
            <FormItem>
              <FormLabel>Sale Price (VND)</FormLabel>
              <FormControl>
                <Input
                  type='number'
                  min={1}
                  step={1000}
                  value={Number.isNaN(field.value) ? '' : field.value}
                  onChange={(e) => {
                    const parsed = e.target.valueAsNumber
                    field.onChange(Number.isNaN(parsed) ? 0 : parsed)
                  }}
                />
              </FormControl>
              <FormMessage />
            </FormItem>
          )}
        />

        <FormField
          control={control}
          name={`items.${index}.quota`}
          render={({ field }) => (
            <FormItem>
              <FormLabel>
                Quota
                {typeof availableStock === 'number' && (
                  <span className='ml-1 text-xs font-normal text-muted-foreground'>
                    (max {availableStock})
                  </span>
                )}
              </FormLabel>
              <FormControl>
                <Input
                  type='number'
                  min={1}
                  step={1}
                  value={Number.isNaN(field.value) ? '' : field.value}
                  onChange={(e) => {
                    const parsed = e.target.valueAsNumber
                    field.onChange(Number.isNaN(parsed) ? 0 : parsed)
                  }}
                />
              </FormControl>
              {quotaExceedsStock && (
                <p className='flex items-center gap-1 text-xs text-amber-600 dark:text-amber-400'>
                  <AlertTriangle className='size-3 shrink-0' />
                  Exceeds available stock ({availableStock})
                </p>
              )}
              <FormMessage />
            </FormItem>
          )}
        />

        <FormField
          control={control}
          name={`items.${index}.per_user_limit`}
          render={({ field }) => (
            <FormItem>
              <FormLabel>Limit / Customer</FormLabel>
              <FormControl>
                <Input
                  type='number'
                  min={1}
                  step={1}
                  value={Number.isNaN(field.value) ? '' : field.value}
                  onChange={(e) => {
                    const parsed = e.target.valueAsNumber
                    field.onChange(Number.isNaN(parsed) ? 0 : parsed)
                  }}
                />
              </FormControl>
              <FormMessage />
            </FormItem>
          )}
        />
      </div>
    </div>
  )
}

interface FlashSaleDrawerProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  flashSale?: FlashSale | null
}

export function FlashSaleDrawer({
  open,
  onOpenChange,
  flashSale,
}: FlashSaleDrawerProps) {
  const isEdit = Boolean(flashSale?.uuid)
  const { createFlashSale, updateFlashSale } = useFlashSaleMutations()
  const { data: productsResult } = useProducts({ page: 1, limit: 100 })
  const products = productsResult?.data ?? []

  const form = useForm<FlashSaleFormValues>({
    resolver: zodResolver(flashSaleSchema),
    defaultValues: {
      title: '',
      starts_at: '',
      ends_at: '',
      items: [
        {
          product_uuid: '',
          variant_uuid: '',
          sale_price: 100000,
          quota: 10,
          per_user_limit: 1,
        },
      ],
    },
  })

  const { fields, append, remove } = useFieldArray({
    control: form.control,
    name: 'items',
  })

  useEffect(() => {
    if (!open) return

    if (flashSale) {
      form.reset({
        title: flashSale.title,
        starts_at: toLocalDateTimeInput(flashSale.starts_at),
        ends_at: toLocalDateTimeInput(flashSale.ends_at),
        items:
          flashSale.items && flashSale.items.length > 0
            ? flashSale.items.map((item) => ({
                product_uuid: item.product_uuid,
                variant_uuid: item.variant_uuid ?? '',
                sale_price: item.sale_price,
                quota: item.quota,
                per_user_limit: item.per_user_limit || 1,
              }))
            : [
                {
                  product_uuid: '',
                  variant_uuid: '',
                  sale_price: 100000,
                  quota: 10,
                  per_user_limit: 1,
                },
              ],
      })
    } else {
      const start = new Date(Date.now() + 15 * 60 * 1000)
      const end = new Date(start.getTime() + 2 * 60 * 60 * 1000)
      form.reset({
        title: '',
        starts_at: toLocalDateTimeInput(start.toISOString()),
        ends_at: toLocalDateTimeInput(end.toISOString()),
        items: [
          {
            product_uuid: '',
            variant_uuid: '',
            sale_price: 100000,
            quota: 10,
            per_user_limit: 1,
          },
        ],
      })
    }
  }, [open, flashSale, form])

  const isSubmitting = createFlashSale.isPending || updateFlashSale.isPending

  const onSubmit = async (values: FlashSaleFormValues) => {
    const payload = {
      title: values.title.trim(),
      starts_at: new Date(values.starts_at).toISOString(),
      ends_at: new Date(values.ends_at).toISOString(),
      items: values.items.map((item) => ({
        product_uuid: item.product_uuid,
        variant_uuid: item.variant_uuid || undefined,
        sale_price: item.sale_price,
        quota: item.quota,
        per_user_limit: item.per_user_limit,
      })),
    }

    try {
      if (isEdit && flashSale?.uuid) {
        await updateFlashSale.mutateAsync({
          uuid: flashSale.uuid,
          payload,
        })
        toast.success(`Flash sale "${payload.title}" updated successfully`)
      } else {
        await createFlashSale.mutateAsync(payload)
        toast.success(`Flash sale "${payload.title}" created and warmed in Redis`)
      }
      onOpenChange(false)
    } catch (err: unknown) {
      const msg =
        err instanceof Error ? err.message : 'Failed to save flash sale'
      toast.error(msg)
    }
  }

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent
        side='right'
        className='w-full sm:max-w-2xl overflow-y-auto p-0'
      >
        <SheetHeader className='border-b px-6 py-4'>
          <SheetTitle>
            {isEdit ? 'Edit Flash Sale Campaign' : 'Create Flash Sale Campaign'}
          </SheetTitle>
          <SheetDescription>
            {isEdit
              ? 'Update window, pricing, or quota for this scheduled campaign.'
              : 'Configure a time-boxed campaign with atomic Redis slot reservations.'}
          </SheetDescription>
        </SheetHeader>

        <Form {...form}>
          <form
            id='flash-sale-form'
            onSubmit={form.handleSubmit(onSubmit)}
            className='flex flex-1 flex-col gap-5 px-6 py-5'
          >
            <FormField
              control={form.control}
              name='title'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>Campaign Title</FormLabel>
                  <FormControl>
                    <Input
                      placeholder='e.g. Midnight Mechanical Keyboard Drop'
                      {...field}
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />

            <div className='grid grid-cols-1 gap-4 sm:grid-cols-2'>
              <FormField
                control={form.control}
                name='starts_at'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>Starts At</FormLabel>
                    <FormControl>
                      <Input type='datetime-local' {...field} />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <FormField
                control={form.control}
                name='ends_at'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>Ends At</FormLabel>
                    <FormControl>
                      <Input type='datetime-local' {...field} />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </div>

            <div className='space-y-3'>
              <div className='flex items-center justify-between'>
                <div>
                  <h4 className='text-sm font-semibold'>Flash Sale Items</h4>
                  <p className='text-xs text-muted-foreground'>
                    Quota cannot exceed available inventory. Coupons do not apply
                    to flash items.
                  </p>
                </div>
                <Button
                  type='button'
                  variant='outline'
                  size='sm'
                  className='gap-1.5'
                  onClick={() =>
                    append({
                      product_uuid: '',
                      variant_uuid: '',
                      sale_price: 100000,
                      quota: 10,
                      per_user_limit: 1,
                    })
                  }
                >
                  <Plus className='size-3.5' />
                  Add Item
                </Button>
              </div>

              <div className='space-y-3'>
                {fields.map((field, index) => (
                  <FlashSaleItemRow
                    key={field.id}
                    index={index}
                    control={form.control}
                    setValue={form.setValue}
                    products={products}
                    canRemove={fields.length > 1}
                    onRemove={() => remove(index)}
                  />
                ))}
              </div>
            </div>
          </form>
        </Form>

        <SheetFooter className='flex-row justify-end gap-2 border-t px-6 py-4'>
          <Button
            type='button'
            variant='outline'
            onClick={() => onOpenChange(false)}
            disabled={isSubmitting}
          >
            Cancel
          </Button>
          <Button
            type='submit'
            form='flash-sale-form'
            disabled={isSubmitting}
          >
            {isSubmitting
              ? 'Saving...'
              : isEdit
                ? 'Save Changes'
                : 'Create Campaign'}
          </Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  )
}
