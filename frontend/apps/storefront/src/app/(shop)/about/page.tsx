import React from "react";
import type { Metadata } from "next";
import Link from "next/link";
import {
  ShieldCheck,
  Award,
  Package,
  RefreshCw,
  ArrowRight,
  Truck,
  Headphones,
} from "lucide-react";

export const metadata: Metadata = {
  title: "About Us — GOshop",
  description:
    "Learn about GOshop, our commitment to genuine tech and gaming gear, transparent pricing, and tracked nationwide delivery.",
};

const COMMITMENTS = [
  {
    title: "Licensed Hardware",
    detail: "Sourced directly from verified brands and distributors",
    icon: Award,
  },
  {
    title: "Quality Checked",
    detail: "Inspected and sealed before warehouse dispatch",
    icon: ShieldCheck,
  },
  {
    title: "Tracked Delivery",
    detail: "Nationwide shipping with live GHN status updates",
    icon: Truck,
  },
  {
    title: "30-Day Returns",
    detail: "Clear return and warranty handling for defective items",
    icon: RefreshCw,
  },
];

const OPERATING_PILLARS = [
  {
    title: "Verified Catalog & Pricing",
    description:
      "Every product listed on GOshop carries clear technical specifications, real-time inventory availability, and transparent pricing with no hidden checkout fees.",
    icon: Package,
  },
  {
    title: "Fast Order Fulfillment",
    description:
      "Orders are confirmed immediately, packed at our fulfillment center, and handed to GHN with step-by-step tracking visible in your account.",
    icon: Truck,
  },
  {
    title: "Responsive After-Sales Support",
    description:
      "Our support team assists with product compatibility, order changes, warranty claims, and returns directly through live chat, hotline, or email.",
    icon: Headphones,
  },
];

export default function AboutPage() {
  return (
    <div className="bg-[#F5F5F5] min-h-screen py-6 sm:py-8">
      <div className="max-w-7xl mx-auto px-4 sm:px-6 space-y-4">
        {/* Breadcrumb */}
        <nav
          aria-label="Breadcrumb"
          className="flex items-center gap-1.5 text-xs text-[#737373] font-body"
        >
          <Link href="/" className="hover:text-[#007D9C] transition-colors">
            Home
          </Link>
          <span aria-hidden="true">/</span>
          <span className="text-[#262626] font-semibold">About Us</span>
        </nav>

        {/* Hero Banner (Go-Cyan brand surface, flat retail geometry) */}
        <section className="bg-white rounded-[10px] text-black sm:p-8">
          <div className="max-w-3xl space-y-3">
            <p className="text-xs font-semibold text-black font-heading">
              About GOshop
            </p>
            <h1 className="text-2xl sm:text-4xl font-bold tracking-tight leading-tight font-heading">
              Genuine Tech &amp; Gaming Gear, Delivered with Clarity.
            </h1>
            <p className="text-sm sm:text-base text-black leading-relaxed font-body">
              GOshop is an online retail store built for developers, gamers, and
              everyday tech buyers. We focus on authentic hardware—from laptops,
              audio gear, and peripherals to smart devices—backed by clear
              specs, live stock visibility, and dependable delivery.
            </p>
          </div>
        </section>

        {/* Service Commitments Strip (matches Homepage TrustBadges rhythm) */}
        <section
          aria-label="Service commitments"
          className="bg-white rounded-[10px] border border-[#ECECEC] p-4 sm:p-5"
        >
          <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4 lg:gap-0 lg:divide-x lg:divide-[#ECECEC]">
            {COMMITMENTS.map((item) => {
              const Icon = item.icon;
              return (
                <div
                  key={item.title}
                  className="flex items-start gap-3 lg:px-5 first:lg:pl-1 last:lg:pr-1"
                >
                  <Icon
                    className="w-5 h-5 text-[#007D9C] shrink-0 mt-0.5"
                    aria-hidden="true"
                  />
                  <div className="min-w-0">
                    <h2 className="text-sm font-bold text-[#262626] font-heading">
                      {item.title}
                    </h2>
                    <p className="text-xs text-[#737373] mt-0.5 leading-snug font-body">
                      {item.detail}
                    </p>
                  </div>
                </div>
              );
            })}
          </div>
        </section>

        {/* Mission & Quality */}
        <section className="grid grid-cols-1 md:grid-cols-2 gap-4">
          <div className="bg-white rounded-[10px] border border-[#ECECEC] p-6 space-y-2.5">
            <h2 className="text-lg sm:text-xl font-bold text-[#262626] font-heading">
              Our Focus
            </h2>
            <p className="text-sm text-[#525252] leading-relaxed font-body">
              Buying hardware online should not require guessing specifications
              or chasing shipping updates. We organize every listing around real
              specs, verified availability, and straightforward checkout so you
              can compare and order with confidence.
            </p>
          </div>

          <div className="bg-white rounded-[10px] border border-[#ECECEC] p-6 space-y-2.5">
            <h2 className="text-lg sm:text-xl font-bold text-[#262626] font-heading">
              Quality &amp; Warranty Standard
            </h2>
            <p className="text-sm text-[#525252] leading-relaxed font-body">
              All items are sourced through authorized channels and checked
              before dispatch. Eligible orders include a 30-day return window
              for defective goods and full manufacturer warranty support.
            </p>
          </div>
        </section>

        {/* How We Operate */}
        <section className="bg-white rounded-[10px] border border-[#ECECEC] p-6 space-y-5">
          <div className="space-y-1">
            <h2 className="text-lg sm:text-xl font-bold text-[#262626] font-heading">
              How We Operate
            </h2>
            <p className="text-sm text-[#737373] font-body">
              Three practical standards behind every order placed on GOshop.
            </p>
          </div>

          <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
            {OPERATING_PILLARS.map((pillar) => {
              const Icon = pillar.icon;
              return (
                <div
                  key={pillar.title}
                  className="p-4 rounded-lg bg-[#FAFAFA] border border-[#ECECEC] space-y-2"
                >
                  <div className="flex items-center gap-2 text-[#007D9C]">
                    <Icon className="w-4 h-4 shrink-0" aria-hidden="true" />
                    <h3 className="text-sm font-bold text-[#262626] font-heading">
                      {pillar.title}
                    </h3>
                  </div>
                  <p className="text-xs text-[#525252] leading-relaxed font-body">
                    {pillar.description}
                  </p>
                </div>
              );
            })}
          </div>
        </section>

        {/* Compact Bottom Action Bar */}
        <section className="bg-white rounded-[10px] border border-[#ECECEC] p-6 flex flex-col sm:flex-row items-start sm:items-center justify-between gap-4">
          <div className="space-y-1">
            <h2 className="text-lg font-bold text-[#262626] font-heading">
              Ready to browse the catalog?
            </h2>
            <p className="text-sm text-[#737373] font-body">
              Explore our current stock of laptops, peripherals, audio gear, and
              daily flash deals.
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2.5 shrink-0">
            <Link
              href="/products"
              className="inline-flex items-center gap-2 px-5 py-2.5 rounded-[6px] bg-[#007D9C] hover:bg-[#00637C] text-white text-sm font-semibold transition-colors font-heading"
            >
              <span>Browse Products</span>
              <ArrowRight className="w-4 h-4" aria-hidden="true" />
            </Link>
            <Link
              href="/contact"
              className="inline-flex items-center gap-2 px-5 py-2.5 rounded-[6px] bg-[#F5F5F5] hover:bg-[#E6F7FB] text-[#262626] hover:text-[#007D9C] text-sm font-semibold transition-colors font-heading"
            >
              <span>Contact Support</span>
            </Link>
          </div>
        </section>
      </div>
    </div>
  );
}
