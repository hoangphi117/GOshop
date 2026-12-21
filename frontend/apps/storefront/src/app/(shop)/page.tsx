import React from "react";
import Link from "next/link";
import Image from "next/image";
import { cookies } from "next/headers";
import {
  getActiveFlashSale,
  getBanners,
  getMainCategories,
  getProducts,
  getRecommendations,
} from "@/lib/api-server";
import { getImageUrl } from "@/lib/utils";
import { HeroBanner } from "@/components/home/hero-banner";
import { FlashDeals } from "@/components/home/flash-deals";
import { CategoryShowcase } from "@/components/home/category-showcase";
import { RecommendationSection } from "@/components/home/recommendation-section";
import { HomePopup } from "@/components/home/home-popup";
import { LoadMoreCategories } from "@/components/home/load-more-categories";

// Dynamic rendering ensures freshly updated products & categories display instantly
export const revalidate = 0;

export default async function HomePage() {
  // Minted by src/proxy.ts before this render, so the shelf below is the
  // visitor's own and not the best-seller fallback.
  const anonId = (await cookies()).get("goshop_anon_id")?.value;

  // Fetch core homepage data concurrently from Go backend
  const [
    banners,
    subBanners,
    middleBanners,
    categories,
    initialShelf,
    bestSellersData,
    activeFlashSale,
    popupBanners,
  ] = await Promise.all([
    getBanners("home_main"),
    getBanners("home_sub"),
    getBanners("home_middle"),
    getMainCategories(),
    getRecommendations(12, anonId, "trending"),
    getProducts({ sort: "sales_desc", limit: 12 }),
    getActiveFlashSale(),
    getBanners("home_popup"),
  ]);

  // Fetch 10 products for each of the first 5 categories concurrently
  const featuredCategories = categories.slice(0, 5);
  const remainingCategories = categories.slice(5);
  const categoryShelves = await Promise.all(
    featuredCategories.map(async (cat) => {
      const res = await getProducts({ category: cat.slug, limit: 10 });
      return {
        category: cat,
        products: res?.products || [],
      };
    }),
  );

  const visibleCategoryShelves = categoryShelves.filter(
    (shelf) => shelf.products.length > 0,
  );

  const categoryPerks = [
    "Free Nationwide Delivery",
    "1-to-1 Warranty Exchange",
    "Genuine Authorized Gear",
    "30-Day Easy Returns",
    "Tracked GHN Express",
  ];

  return (
    <div className="flex flex-col min-h-screen bg-[#F5F5F5] pb-6">
      {/* 0. Promo modal — once per session, never blocks the page underneath */}
      <HomePopup banners={popupBanners} />

      {/* 1. Hero Bento Showcase (8/12 carousel + 4/12 sub-banners) */}
      <HeroBanner banners={banners} subBanners={subBanners} />

      {/* 2. Quick Category Shortcut Strip (GearVN navigation-first rhythm) */}
      <CategoryShowcase categories={categories} />

      {/* 3. Active Flash Sale Campaign (renders nothing when no campaign is active) */}
      <FlashDeals campaign={activeFlashSale} />

      {/* 4. Personalized / Trending shelf */}
      <RecommendationSection
        initialShelf={initialShelf}
        limit={12}
        tier="trending"
      />

      {/* 5. Best Sellers shelf */}
      <RecommendationSection
        initialShelf={{
          source: "best_sellers",
          items: bestSellersData?.products || [],
        }}
        limit={12}
        title="Best Sellers"
        eyebrow="Shop the crowd favourites"
        subtitle="Top-rated and most bought this week"
        seeAllHref="/products?sort=sales_desc"
        isStatic={true}
      />

      {/* 5.5 Middle Promotional Banners (Hero-style 2-column Bento, position "home_middle") */}
      {middleBanners.length > 0 && (() => {
        const resolveHref = (url?: string) => {
          const raw = url || "/products";
          return raw.startsWith("/category/")
            ? `/products?category=${raw.replace("/category/", "").trim()}`
            : raw;
        };
        const leadBanner = middleBanners[0];
        const sideBanners = middleBanners.slice(1, 3);
        const hasSideBanners = sideBanners.length > 0;

        return (
          <section
            aria-label="Featured promotions"
            className="w-full max-w-7xl mx-auto px-4 sm:px-6 mb-4"
          >
            <div className="grid grid-cols-1 lg:grid-cols-12 gap-3">
              {/* Left column (8/12 when paired, 12/12 if single) */}
              <Link
                href={resolveHref(leadBanner.link_url)}
                aria-label={leadBanner.title || "Featured promotion"}
                className={`${
                  hasSideBanners ? "lg:col-span-8" : "lg:col-span-12"
                } group relative block overflow-hidden rounded-[10px] border border-[#ECECEC] bg-white hover:border-[#007D9C]/50 transition-colors aspect-[16/7] sm:aspect-[21/8] lg:aspect-auto lg:h-[220px] xl:h-[240px]`}
              >
                <Image
                  src={getImageUrl(leadBanner.image_url)}
                  alt={leadBanner.title || "Featured promotion"}
                  fill
                  sizes={
                    hasSideBanners ? "(max-width: 1024px) 100vw, 67vw" : "100vw"
                  }
                  className="object-cover group-hover:scale-[1.02] transition-transform duration-300"
                />
              </Link>

              {/* Right column (4/12): 2 stacked banners matching HeroBanner */}
              {hasSideBanners && (
                <div
                  className={`lg:col-span-4 grid gap-3 lg:h-[220px] xl:h-[240px] ${
                    sideBanners.length === 1
                      ? "grid-cols-1"
                      : "grid-cols-2 lg:grid-cols-1 lg:grid-rows-2"
                  }`}
                >
                  {sideBanners.map((banner, idx) => (
                    <Link
                      key={banner.uuid || idx}
                      href={resolveHref(banner.link_url)}
                      aria-label={banner.title || `Featured promotion ${idx + 2}`}
                      className="group relative block w-full h-24 sm:h-28 lg:h-full overflow-hidden rounded-[10px] border border-[#ECECEC] bg-white hover:border-[#007D9C]/50 transition-colors"
                    >
                      <Image
                        src={getImageUrl(banner.image_url)}
                        alt={banner.title || `Featured promotion ${idx + 2}`}
                        fill
                        sizes="(max-width: 1024px) 50vw, 33vw"
                        className="object-cover group-hover:scale-[1.02] transition-transform duration-300"
                      />
                    </Link>
                  ))}
                </div>
              )}
            </div>
          </section>
        );
      })()}

      {/* 6. Category Product Carousels (5 categories × 10 products each) */}
      {visibleCategoryShelves.map(({ category, products }, idx) => {
        const categoryTitle =
          category.category_name || category.name || category.slug;
        const subcategories = (category.children || []).map((sub) => ({
          name: sub.category_name || sub.name || sub.slug,
          href: `/products?category=${sub.slug}`,
        }));
        return (
          <RecommendationSection
            key={category.uuid || category.slug}
            initialShelf={{ source: "category", items: products }}
            limit={10}
            title={categoryTitle}
            subtitle=""
            highlightPerk={categoryPerks[idx % categoryPerks.length]}
            subcategories={subcategories}
            seeAllHref={`/products?category=${category.slug}`}
            isStatic={true}
          />
        );
      })}

      {/* 7. Load More remaining category carousels / Browse All Products */}
      <LoadMoreCategories
        remainingCategories={remainingCategories}
        startIndex={visibleCategoryShelves.length}
        categoryPerks={categoryPerks}
        firstCategorySlug={categories[0]?.slug}
      />
    </div>
  );
}
