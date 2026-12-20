import React from 'react'
import Link from 'next/link'
import { notFound } from 'next/navigation'
import {
  getActiveFlashSale,
  getProductByUuidOrSlug,
  getProducts,
  getProductReviewSummary,
  getProductReviews,
} from '@/lib/api-server'
import { ProductDetailView } from '@/components/product/product-detail-view'
import { ProductGrid } from '@/components/product/product-grid'
import { ProductViewTracker } from '@/components/product/product-view-tracker'
import { SimilarProducts } from '@/components/product/similar-products'
import { RecentlyViewedShelf } from '@/components/product/recently-viewed-shelf'
import { ChevronRight } from 'lucide-react'
import type { Metadata } from 'next'

interface ProductPageProps {
  params: Promise<{ slug: string }>
  searchParams?: Promise<{ variant?: string }>
}

export async function generateMetadata({
  params,
}: ProductPageProps): Promise<Metadata> {
  const { slug } = await params
  const product = await getProductByUuidOrSlug(slug)

  if (!product) {
    return {
      title: 'Product Not Found — GOshop',
    }
  }

  return {
    title: `${product.name} — GOshop`,
    description:
      product.description?.slice(0, 160) ||
      `Buy ${product.name} at best prices on GOshop. Fast shipping, guaranteed authenticity.`,
  }
}

export const revalidate = 5

export default async function ProductDetailPage({
  params,
  searchParams,
}: ProductPageProps) {
  const { slug } = await params
  const resolvedSearchParams = searchParams ? await searchParams : undefined
  const initialVariantUuid =
    typeof resolvedSearchParams?.variant === 'string'
      ? resolvedSearchParams.variant
      : undefined
  const product = await getProductByUuidOrSlug(slug)

  if (!product) {
    notFound()
  }

  // Fetch related products, review summary, initial reviews, and active flash sale in parallel
  const [relatedData, reviewSummary, reviewsData, activeFlashSale] = await Promise.all([
    getProducts({
      category: product.category_uuid || product.category_name,
      limit: 4,
    }),
    getProductReviewSummary(product.uuid),
    getProductReviews(product.uuid, { limit: 10, order_by: 'created_at', sort: 'desc' }),
    getActiveFlashSale(),
  ])

  const relatedProducts = (relatedData.products || []).filter(
    (p) => p.uuid !== product.uuid
  )

  return (
    <div className="bg-[#F5F5F5] min-h-screen py-4 sm:py-6">
      <div className="max-w-7xl mx-auto px-4 sm:px-6 space-y-4">
        <ProductViewTracker productUuid={product.uuid} />
        {/* Breadcrumb Navigation */}
        <nav aria-label="Breadcrumb" className="flex items-center gap-2 text-xs text-[#525252]">
          <Link href="/" className="hover:text-[#007D9C] transition-colors">
            Home
          </Link>
          <ChevronRight className="w-3.5 h-3.5 text-[#A3A3A3]" aria-hidden="true" />
          <Link href="/products" className="hover:text-[#007D9C] transition-colors">
            Catalog
          </Link>
          {product.category_name && (
            <>
              <ChevronRight className="w-3.5 h-3.5 text-[#A3A3A3]" aria-hidden="true" />
              <Link
                href={`/products?category=${encodeURIComponent(product.category_uuid || '')}`}
                className="hover:text-[#007D9C] transition-colors"
              >
                {product.category_name}
              </Link>
            </>
          )}
          <ChevronRight className="w-3.5 h-3.5 text-[#A3A3A3]" aria-hidden="true" />
          <span className="font-semibold text-[#262626] truncate max-w-xs sm:max-w-md">
            {product.name}
          </span>
        </nav>

        {/* Interactive Product Details */}
        <ProductDetailView
          product={product}
          initialSummary={reviewSummary}
          initialReviews={reviewsData?.reviews || []}
          activeFlashSale={activeFlashSale}
          initialVariantUuid={initialVariantUuid}
        />

        {/* Related Products Section */}
        {relatedProducts.length > 0 && (
          <section className="bg-white rounded-[10px] border border-[#ECECEC] p-4 sm:p-5 space-y-4">
            <div className="flex items-center justify-between gap-4">
              <div>
                <h2 className="text-lg sm:text-xl font-bold text-[#262626] tracking-tight font-heading">
                  Frequently Paired With
                </h2>
                <p className="text-xs text-[#737373] mt-0.5">
                  Complete your gear setup with matching hardware accessories.
                </p>
              </div>
              <Link
                href="/products"
                className="text-sm font-semibold text-[#007D9C] hover:text-[#00637C] transition-colors shrink-0 font-heading"
              >
                See all
              </Link>
            </div>

            <ProductGrid products={relatedProducts} />
          </section>
        )}

        {/* Vector nearest neighbours (server filters self + out of stock) */}
        <SimilarProducts productUuid={product.uuid} />

        {/* Local view history, resolved against the live catalog */}
        <RecentlyViewedShelf excludeUuid={product.uuid} />
      </div>
    </div>
  )
}
