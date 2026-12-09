import { useEffect, useState } from 'react'
import { z } from 'zod'
import {
  useFieldArray,
  useForm,
  useWatch,
  type Control,
  type UseFormSetValue,
} from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { useNavigate } from '@tanstack/react-router'
import {
  Plus,
  Trash2,
  AlertTriangle,
  ArrowLeft,
  Zap,
  Check,
  ChevronsUpDown,
} from 'lucide-react'
import { toast } from 'sonner'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from '@/components/ui/command'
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
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { DashboardHeader } from '@/components/layout/dashboard-header'
import { Main } from '@/components/layout/main'
import {
  useProduct,
  useProducts,
  useProductVariants,
} from '@/features/products/hooks/use-products'
import { useFlashSales, useFlashSaleMutations } from '../hooks/use-flash-sales'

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
  .superRefine((data, ctx) => {
    const seenExact = new Map<string, number>()
    const seenWideByProduct = new Map<string, number>()
    const seenVariantByProduct = new Map<string, number>()

    data.items.forEach((item, index) => {
      const productId = item.product_uuid.trim()
      if (!productId) return
      const variantId = item.variant_uuid.trim()
      const exactKey = variantId ? `${productId}:${variantId}` : productId

      if (seenExact.has(exactKey)) {
        ctx.addIssue({
          code: 'custom',
          message: 'This product/variant is already added to this campaign',
          path: ['items', index, variantId ? 'variant_uuid' : 'product_uuid'],
        })
        return
      }
      seenExact.set(exactKey, index)

      if (!variantId) {
        if (seenVariantByProduct.has(productId)) {
          ctx.addIssue({
            code: 'custom',
            message:
              'Cannot mix "All variants" with a specific variant for the same product',
            path: ['items', index, 'variant_uuid'],
          })
          return
        }
        seenWideByProduct.set(productId, index)
      } else {
        if (seenWideByProduct.has(productId)) {
          ctx.addIssue({
            code: 'custom',
            message:
              'Cannot mix "All variants" with a specific variant for the same product',
            path: ['items', index, 'variant_uuid'],
          })
          return
        }
        seenVariantByProduct.set(productId, index)
      }
    })
  })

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
  canRemove: boolean
  onRemove: () => void
}

function FlashSaleItemRow({
  index,
  control,
  setValue,
  canRemove,
  onRemove,
}: FlashSaleItemRowProps) {
  const [productOpen, setProductOpen] = useState(false)
  const [searchInput, setSearchInput] = useState('')
  const [debouncedSearch, setDebouncedSearch] = useState('')

  useEffect(() => {
    const timer = setTimeout(() => {
      setDebouncedSearch(searchInput.trim())
    }, 250)
    return () => clearTimeout(timer)
  }, [searchInput])

  const productUuid = useWatch({
    control,
    name: `items.${index}.product_uuid`,
  })
  const variantUuid = useWatch({
    control,
    name: `items.${index}.variant_uuid`,
  })
  const salePrice = useWatch({
    control,
    name: `items.${index}.sale_price`,
  })
  const quota = useWatch({
    control,
    name: `items.${index}.quota`,
  })

  const { data: productsResult, isFetching: isSearchingProducts } = useProducts(
    {
      page: 1,
      limit: 30,
      search: debouncedSearch || undefined,
    }
  )
  const searchProducts = productsResult?.data ?? []

  const { data: productDetail } = useProduct(productUuid || undefined)
  const { data: fetchedVariants = [] } = useProductVariants(
    productUuid || undefined
  )
  const listedProduct = searchProducts.find((p) => p.uuid === productUuid)
  const resolvedProduct = productDetail ?? listedProduct
  const variants =
    fetchedVariants.length > 0
      ? fetchedVariants
      : (productDetail?.variants ?? listedProduct?.variants ?? [])
  const selectedVariant = variantUuid
    ? variants.find((v) => v.uuid === variantUuid)
    : undefined
  const regularPrice = selectedVariant?.price ?? resolvedProduct?.price
  const availableStock = selectedVariant
    ? (selectedVariant.stock ?? resolvedProduct?.stock)
    : resolvedProduct?.stock
  const quotaExceedsStock =
    typeof availableStock === 'number' &&
    Number.isFinite(quota) &&
    quota > availableStock

  const discountPct =
    regularPrice &&
    regularPrice > 0 &&
    Number.isFinite(salePrice) &&
    salePrice > 0 &&
    salePrice < regularPrice
      ? Math.round(((regularPrice - salePrice) / regularPrice) * 100)
      : 0

  return (
    <div className='space-y-4 rounded-lg border bg-muted/20 p-4'>
      <div className='flex items-center justify-between gap-2'>
        <span className='text-xs font-semibold uppercase tracking-wider text-muted-foreground'>
          Item #{index + 1}
        </span>
        {canRemove && (
          <Button
            type='button'
            variant='ghost'
            size='sm'
            className='h-7 gap-1 text-destructive hover:text-destructive'
            onClick={onRemove}
          >
            <Trash2 className='size-3.5' />
            Remove
          </Button>
        )}
      </div>

      <div className='grid grid-cols-1 gap-4 md:grid-cols-2'>
        <FormField
          control={control}
          name={`items.${index}.product_uuid`}
          render={({ field }) => (
            <FormItem className='flex min-w-0 flex-col'>
              <FormLabel>Product</FormLabel>
              <Popover open={productOpen} onOpenChange={setProductOpen}>
                <PopoverTrigger asChild>
                  <FormControl>
                    <Button
                      type='button'
                      variant='outline'
                      role='combobox'
                      aria-expanded={productOpen}
                      className={cn(
                        'h-auto min-h-9 w-full justify-between whitespace-normal py-2 text-left font-normal',
                        !field.value && 'text-muted-foreground'
                      )}
                    >
                      <span className='min-w-0 flex-1 break-words'>
                        {resolvedProduct?.name
                          ? `${resolvedProduct.name} (Stock: ${resolvedProduct.stock ?? 0})`
                          : field.value || 'Search and select a product...'}
                      </span>
                      <ChevronsUpDown className='ml-2 size-4 shrink-0 opacity-50' />
                    </Button>
                  </FormControl>
                </PopoverTrigger>
                <PopoverContent
                  className='w-[var(--radix-popover-trigger-width)] min-w-[320px] p-0'
                  align='start'
                >
                  <Command shouldFilter={false}>
                    <CommandInput
                      placeholder='Search products by name...'
                      value={searchInput}
                      onValueChange={setSearchInput}
                    />
                    <CommandList>
                      <CommandEmpty>
                        {isSearchingProducts
                          ? 'Searching products...'
                          : 'No products found.'}
                      </CommandEmpty>
                      <CommandGroup>
                        {searchProducts.map((p) =>
                          p.uuid ? (
                            <CommandItem
                              key={p.uuid}
                              value={p.uuid}
                              onSelect={() => {
                                field.onChange(p.uuid!)
                                setValue(`items.${index}.variant_uuid`, '')
                                if (p.price && p.price > 0) {
                                  setValue(
                                    `items.${index}.sale_price`,
                                    Math.max(1, Math.round(p.price * 0.8))
                                  )
                                }
                                setProductOpen(false)
                              }}
                            >
                              <Check
                                className={cn(
                                  'mr-2 size-4 shrink-0',
                                  field.value === p.uuid
                                    ? 'opacity-100'
                                    : 'opacity-0'
                                )}
                              />
                              <div className='min-w-0 flex-1'>
                                <div className='truncate font-medium'>
                                  {p.name || p.uuid}
                                </div>
                                <div className='text-xs text-muted-foreground'>
                                  {formatVnd(p.price)} · Stock: {p.stock ?? 0}
                                </div>
                              </div>
                            </CommandItem>
                          ) : null
                        )}
                      </CommandGroup>
                    </CommandList>
                  </Command>
                </PopoverContent>
              </Popover>
              <FormMessage />
            </FormItem>
          )}
        />

        <FormField
          control={control}
          name={`items.${index}.variant_uuid`}
          render={({ field }) => (
            <FormItem className='min-w-0'>
              <FormLabel>
                Variant (Optional)
                {productUuid && (
                  <span className='ml-1 text-xs font-normal text-muted-foreground'>
                    ({variants.length} available)
                  </span>
                )}
              </FormLabel>
              <Select
                disabled={!productUuid}
                value={field.value || ALL_VARIANTS_VALUE}
                onValueChange={(val) => {
                  const nextVariantUuid = val === ALL_VARIANTS_VALUE ? '' : val
                  field.onChange(nextVariantUuid)
                  const pickedVariant = variants.find(
                    (v) => v.uuid === nextVariantUuid
                  )
                  const basePrice =
                    pickedVariant?.price ?? resolvedProduct?.price
                  if (basePrice && basePrice > 0) {
                    setValue(
                      `items.${index}.sale_price`,
                      Math.max(1, Math.round(basePrice * 0.8))
                    )
                  }
                }}
              >
                <FormControl>
                  <SelectTrigger className='h-auto min-h-9 w-full whitespace-normal py-2 text-left data-[size=default]:h-auto *:data-[slot=select-value]:line-clamp-none *:data-[slot=select-value]:whitespace-normal *:data-[slot=select-value]:break-words'>
                    <SelectValue placeholder='All variants (product-wide)' />
                  </SelectTrigger>
                </FormControl>
                <SelectContent className='max-w-[var(--radix-select-trigger-width)]'>
                  <SelectItem
                    value={ALL_VARIANTS_VALUE}
                    className='whitespace-normal break-words'
                  >
                    All variants (product-wide)
                  </SelectItem>
                  {variants.map((v) => (
                    <SelectItem
                      key={v.uuid}
                      value={v.uuid}
                      className='whitespace-normal break-words'
                    >
                      {v.title || v.sku} — {formatVnd(v.price)} (Stock:{' '}
                      {v.stock ?? 0})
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
        <div className='flex flex-wrap items-center justify-between gap-3 rounded-md border bg-background px-3 py-2 text-xs text-muted-foreground'>
          <span>
            Regular price:{' '}
            <strong className='text-foreground'>
              {formatVnd(regularPrice)}
            </strong>
            {discountPct > 0 && (
              <span className='ml-2 rounded bg-amber-500/15 px-1.5 py-0.5 font-semibold text-amber-700 dark:text-amber-300'>
                -{discountPct}% off
              </span>
            )}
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

      <div className='grid grid-cols-1 gap-4 sm:grid-cols-3'>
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
                  step='any'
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

interface FlashSaleFormPageProps {
  uuid?: string
}

export function FlashSaleFormPage({ uuid }: FlashSaleFormPageProps) {
  const navigate = useNavigate()
  const isEdit = Boolean(uuid)
  const { createFlashSale, updateFlashSale } = useFlashSaleMutations()

  const { data: campaignsResult, isLoading: isLoadingCampaigns } = useFlashSales(
    { page: 1, limit: 100 },
  )
  const existingSale = isEdit
    ? campaignsResult?.data.find((sale) => sale.uuid === uuid)
    : undefined

  const form = useForm<FlashSaleFormValues>({
    resolver: zodResolver(flashSaleSchema),
    defaultValues: {
      title: '',
      starts_at: toLocalDateTimeInput(
        new Date(Date.now() + 15 * 60 * 1000).toISOString()
      ),
      ends_at: toLocalDateTimeInput(
        new Date(Date.now() + 135 * 60 * 1000).toISOString()
      ),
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
    if (!isEdit || !existingSale) return

    form.reset({
      title: existingSale.title,
      starts_at: toLocalDateTimeInput(existingSale.starts_at),
      ends_at: toLocalDateTimeInput(existingSale.ends_at),
      items:
        existingSale.items && existingSale.items.length > 0
          ? existingSale.items.map((item) => ({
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
  }, [isEdit, existingSale, form])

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
      if (isEdit && uuid) {
        await updateFlashSale.mutateAsync({ uuid, payload })
        toast.success(`Flash sale "${payload.title}" updated successfully`)
      } else {
        await createFlashSale.mutateAsync(payload)
        toast.success(`Flash sale "${payload.title}" created successfully`)
      }
      navigate({ to: '/flash-sales' })
    } catch (err: unknown) {
      const msg =
        err instanceof Error ? err.message : 'Failed to save flash sale'
      toast.error(msg)
    }
  }

  if (isEdit && isLoadingCampaigns) {
    return (
      <>
        <DashboardHeader fixed />
        <Main className='flex flex-1 flex-col gap-4'>
          <div className='text-sm text-muted-foreground'>
            Loading flash sale campaign...
          </div>
        </Main>
      </>
    )
  }

  if (isEdit && !existingSale) {
    return (
      <>
        <DashboardHeader fixed />
        <Main className='flex flex-1 flex-col gap-4'>
          <div className='flex items-center gap-3'>
            <Button
              type='button'
              variant='outline'
              size='sm'
              onClick={() => navigate({ to: '/flash-sales' })}
              className='gap-1.5'
            >
              <ArrowLeft className='size-4' />
              Back to Flash Sales
            </Button>
          </div>
          <Card>
            <CardHeader>
              <CardTitle>Flash Sale Not Found</CardTitle>
              <CardDescription>
                The requested campaign does not exist or could not be loaded.
              </CardDescription>
            </CardHeader>
          </Card>
        </Main>
      </>
    )
  }

  const readOnlyNonScheduled =
    Boolean(isEdit && existingSale && existingSale.status !== 'scheduled')

  return (
    <>
      <DashboardHeader fixed />

      <Main className='flex flex-1 flex-col gap-6'>
        <div className='flex flex-wrap items-center justify-between gap-4'>
          <div className='flex items-center gap-3'>
            <Button
              type='button'
              variant='outline'
              size='icon'
              onClick={() => navigate({ to: '/flash-sales' })}
              title='Back to Flash Sales'
            >
              <ArrowLeft className='size-4' />
            </Button>
            <div>
              <h2 className='flex items-center gap-2 text-2xl font-bold tracking-tight'>
                <Zap className='size-5 text-amber-500' />
                {isEdit ? 'Edit Flash Sale Campaign' : 'Create Flash Sale Campaign'}
              </h2>
              <p className='text-sm text-muted-foreground'>
                {isEdit
                  ? 'Update schedule window, pricing, or slot quota for this campaign.'
                  : 'Configure schedule window, products, flash prices, and slot limits.'}
              </p>
            </div>
          </div>

          <div className='flex items-center gap-2'>
            <Button
              type='button'
              variant='outline'
              onClick={() => navigate({ to: '/flash-sales' })}
              disabled={isSubmitting}
            >
              Cancel
            </Button>
            <Button
              type='submit'
              form='flash-sale-page-form'
              disabled={isSubmitting || readOnlyNonScheduled}
            >
              {isSubmitting
                ? 'Saving...'
                : isEdit
                  ? 'Save Changes'
                  : 'Create Campaign'}
            </Button>
          </div>
        </div>

        {readOnlyNonScheduled && (
          <div className='rounded-lg border border-amber-500/40 bg-amber-500/10 px-4 py-3 text-sm text-amber-800 dark:text-amber-300'>
            This campaign is currently <strong>{existingSale?.status}</strong>. Only
            scheduled campaigns can be edited.
          </div>
        )}

        <Form {...form}>
          <form
            id='flash-sale-page-form'
            onSubmit={form.handleSubmit(onSubmit)}
            className='space-y-6'
          >
            <Card>
              <CardHeader>
                <CardTitle>Campaign Details</CardTitle>
                <CardDescription>
                  Set the campaign name and active time window.
                </CardDescription>
              </CardHeader>
              <CardContent className='space-y-4'>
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

                <div className='grid grid-cols-1 gap-4 md:grid-cols-2'>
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
              </CardContent>
            </Card>

            <Card>
              <CardHeader>
                <CardTitle>Flash Sale Items</CardTitle>
                <CardDescription>
                  Quota cannot exceed available inventory. Coupons do not apply to
                  flash sale items.
                </CardDescription>
              </CardHeader>
              <CardContent className='space-y-4'>
                {fields.map((field, index) => (
                  <FlashSaleItemRow
                    key={field.id}
                    index={index}
                    control={form.control}
                    setValue={form.setValue}
                    canRemove={fields.length > 1}
                    onRemove={() => remove(index)}
                  />
                ))}

                <div className='pt-1'>
                  <Button
                    type='button'
                    variant='outline'
                    className='w-full gap-1.5 border-dashed'
                    disabled={readOnlyNonScheduled}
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
                    <Plus className='size-4' />
                    Add Item
                  </Button>
                </div>
              </CardContent>
            </Card>

            <div className='flex items-center justify-end gap-2 border-t pt-4'>
              <Button
                type='button'
                variant='outline'
                onClick={() => navigate({ to: '/flash-sales' })}
                disabled={isSubmitting}
              >
                Cancel
              </Button>
              <Button
                type='submit'
                disabled={isSubmitting || readOnlyNonScheduled}
              >
                {isSubmitting
                  ? 'Saving...'
                  : isEdit
                    ? 'Save Changes'
                    : 'Create Campaign'}
              </Button>
            </div>
          </form>
        </Form>
      </Main>
    </>
  )
}
