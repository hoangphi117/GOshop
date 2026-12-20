'use client'

import React, { useState } from 'react'
import Link from 'next/link'
import {
  Mail,
  Phone,
  MapPin,
  Clock,
  Send,
  CheckCircle2,
  HelpCircle,
  ArrowRight,
} from 'lucide-react'
import { toast } from 'sonner'

export default function ContactPage() {
  const [name, setName] = useState('')
  const [email, setEmail] = useState('')
  const [phone, setPhone] = useState('')
  const [subject, setSubject] = useState('')
  const [message, setMessage] = useState('')
  const [isSubmitting, setIsSubmitting] = useState(false)
  const [isSubmitted, setIsSubmitted] = useState(false)

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()

    if (!name.trim() || !email.trim() || !message.trim()) {
      toast.error('Please fill in your name, email address, and message.')
      return
    }

    setIsSubmitting(true)

    setTimeout(() => {
      setIsSubmitting(false)
      setIsSubmitted(true)
      toast.success('Inquiry recorded. Our support team will reply to your email.')
    }, 500)
  }

  const mailtoHref = `mailto:support@goshop.com?subject=${encodeURIComponent(
    subject.trim() || 'GOshop Customer Support Inquiry',
  )}&body=${encodeURIComponent(
    `Name: ${name}\nEmail: ${email}${phone ? `\nPhone: ${phone}` : ''}\n\n${message}`,
  )}`

  return (
    <div className="bg-[#F5F5F5] min-h-screen py-6 sm:py-8">
      <div className="max-w-7xl mx-auto px-4 sm:px-6 space-y-4">
        {/* Breadcrumb */}
        <nav aria-label="Breadcrumb" className="flex items-center gap-1.5 text-xs text-[#737373] font-body">
          <Link href="/" className="hover:text-[#007D9C] transition-colors">
            Home
          </Link>
          <span aria-hidden="true">/</span>
          <span className="text-[#262626] font-semibold">Contact</span>
        </nav>

        {/* Page Header */}
        <section className="bg-white rounded-[10px] border border-[#ECECEC] p-6">
          <h1 className="text-2xl sm:text-3xl font-bold text-[#262626] tracking-tight font-heading">
            Contact Support
          </h1>
          <p className="text-sm text-[#525252] mt-1.5 max-w-2xl leading-relaxed font-body">
            Need help with an order, warranty claim, return request, or product compatibility?
            Reach our support team through any channel below.
          </p>
        </section>

        {/* Direct Support Channels (consistent Go-Cyan styling, no rainbow tiles) */}
        <section aria-label="Direct contact channels" className="bg-white rounded-[10px] border border-[#ECECEC] p-4 sm:p-5">
          <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4 lg:gap-0 lg:divide-x lg:divide-[#ECECEC]">
            <div className="flex items-start gap-3 lg:px-5 first:lg:pl-1">
              <Phone className="w-5 h-5 text-[#007D9C] shrink-0 mt-0.5" aria-hidden="true" />
              <div className="min-w-0">
                <h2 className="text-xs font-semibold text-[#737373] font-heading">Hotline</h2>
                <a
                  href="tel:19006868"
                  className="text-base font-bold text-[#007D9C] hover:underline font-heading block mt-0.5"
                >
                  1900-6868
                </a>
                <p className="text-xs text-[#737373] mt-0.5">Order &amp; warranty line</p>
              </div>
            </div>

            <div className="flex items-start gap-3 lg:px-5">
              <Mail className="w-5 h-5 text-[#007D9C] shrink-0 mt-0.5" aria-hidden="true" />
              <div className="min-w-0">
                <h2 className="text-xs font-semibold text-[#737373] font-heading">Email</h2>
                <a
                  href="mailto:support@goshop.com"
                  className="text-sm font-bold text-[#262626] hover:text-[#007D9C] transition-colors break-all block mt-0.5 font-heading"
                >
                  support@goshop.com
                </a>
                <p className="text-xs text-[#737373] mt-0.5">Replies within 2–4 hours</p>
              </div>
            </div>

            <div className="flex items-start gap-3 lg:px-5">
              <Clock className="w-5 h-5 text-[#007D9C] shrink-0 mt-0.5" aria-hidden="true" />
              <div className="min-w-0">
                <h2 className="text-xs font-semibold text-[#737373] font-heading">Support Hours</h2>
                <p className="text-sm font-bold text-[#262626] mt-0.5 font-heading">
                  8:00 AM – 9:00 PM ICT
                </p>
                <p className="text-xs text-[#737373] mt-0.5">Monday – Sunday</p>
              </div>
            </div>

            <div className="flex items-start gap-3 lg:px-5 last:lg:pr-1">
              <MapPin className="w-5 h-5 text-[#007D9C] shrink-0 mt-0.5" aria-hidden="true" />
              <div className="min-w-0">
                <h2 className="text-xs font-semibold text-[#737373] font-heading">Office</h2>
                <p className="text-sm font-bold text-[#262626] mt-0.5 font-heading">
                  District 1, HCMC
                </p>
                <p className="text-xs text-[#737373] mt-0.5">Ho Chi Minh City, Vietnam</p>
              </div>
            </div>
          </div>
        </section>

        {/* Contact Form & Self-Service Help */}
        <div className="grid grid-cols-1 lg:grid-cols-12 gap-4">
          {/* Contact Form (7 cols) */}
          <section className="lg:col-span-7 bg-white rounded-[10px] border border-[#ECECEC] p-6 space-y-5">
            <div className="space-y-1">
              <h2 className="text-lg font-bold text-[#262626] font-heading">
                Send a Support Request
              </h2>
              <p className="text-xs text-[#737373] font-body">
                Include your order number when asking about shipping, cancellations, or returns.
              </p>
            </div>

            {isSubmitted ? (
              <div className="py-10 px-4 text-center space-y-4 rounded-lg bg-[#FAFAFA] border border-[#ECECEC]">
                <CheckCircle2 className="w-10 h-10 text-[#007D9C] mx-auto" aria-hidden="true" />
                <div className="space-y-1">
                  <h3 className="text-base font-bold text-[#262626] font-heading">
                    Request Recorded
                  </h3>
                  <p className="text-sm text-[#525252] max-w-md mx-auto leading-relaxed font-body">
                    Thanks, <strong className="text-[#262626]">{name}</strong>. We have logged your
                    inquiry for <strong className="text-[#262626]">{email}</strong>.
                  </p>
                </div>
                <div className="flex flex-wrap items-center justify-center gap-2.5 pt-1">
                  <a
                    href={mailtoHref}
                    className="inline-flex items-center gap-1.5 px-4 py-2 rounded-[6px] bg-[#007D9C] hover:bg-[#00637C] text-white text-sm font-semibold transition-colors font-heading"
                  >
                    <Mail className="w-4 h-4" aria-hidden="true" />
                    <span>Also Send via Email App</span>
                  </a>
                  <button
                    type="button"
                    onClick={() => {
                      setIsSubmitted(false)
                      setName('')
                      setEmail('')
                      setPhone('')
                      setSubject('')
                      setMessage('')
                    }}
                    className="px-4 py-2 rounded-[6px] bg-white border border-[#D4D4D4] text-sm font-semibold text-[#262626] hover:bg-[#F5F5F5] transition-colors cursor-pointer font-heading"
                  >
                    New Inquiry
                  </button>
                </div>
              </div>
            ) : (
              <form onSubmit={handleSubmit} className="space-y-4">
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
                  <div className="space-y-1.5">
                    <label htmlFor="contact-full-name" className="block text-xs font-semibold text-[#262626]">
                      Full Name <span className="text-rose-500">*</span>
                    </label>
                    <input
                      id="contact-full-name"
                      type="text"
                      required
                      value={name}
                      onChange={(e) => setName(e.target.value)}
                      placeholder="e.g. Alex Nguyen"
                      className="w-full px-3.5 py-2.5 rounded-[6px] bg-white border border-[#D4D4D4] text-sm text-[#262626] placeholder:text-[#94A3B8] focus:outline-none focus:border-[#007D9C] focus:ring-2 focus:ring-[#007D9C]/20"
                    />
                  </div>

                  <div className="space-y-1.5">
                    <label htmlFor="contact-email" className="block text-xs font-semibold text-[#262626]">
                      Email Address <span className="text-rose-500">*</span>
                    </label>
                    <input
                      id="contact-email"
                      type="email"
                      required
                      value={email}
                      onChange={(e) => setEmail(e.target.value)}
                      placeholder="name@example.com"
                      className="w-full px-3.5 py-2.5 rounded-[6px] bg-white border border-[#D4D4D4] text-sm text-[#262626] placeholder:text-[#94A3B8] focus:outline-none focus:border-[#007D9C] focus:ring-2 focus:ring-[#007D9C]/20"
                    />
                  </div>
                </div>

                <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
                  <div className="space-y-1.5">
                    <label htmlFor="contact-phone" className="block text-xs font-semibold text-[#262626]">
                      Phone Number <span className="text-[#737373] font-normal">(Optional)</span>
                    </label>
                    <input
                      id="contact-phone"
                      type="tel"
                      value={phone}
                      onChange={(e) => setPhone(e.target.value)}
                      placeholder="0912 345 678"
                      className="w-full px-3.5 py-2.5 rounded-[6px] bg-white border border-[#D4D4D4] text-sm text-[#262626] placeholder:text-[#94A3B8] focus:outline-none focus:border-[#007D9C] focus:ring-2 focus:ring-[#007D9C]/20"
                    />
                  </div>

                  <div className="space-y-1.5">
                    <label htmlFor="contact-subject" className="block text-xs font-semibold text-[#262626]">
                      Subject
                    </label>
                    <input
                      id="contact-subject"
                      type="text"
                      value={subject}
                      onChange={(e) => setSubject(e.target.value)}
                      placeholder="Order #12345, warranty, return..."
                      className="w-full px-3.5 py-2.5 rounded-[6px] bg-white border border-[#D4D4D4] text-sm text-[#262626] placeholder:text-[#94A3B8] focus:outline-none focus:border-[#007D9C] focus:ring-2 focus:ring-[#007D9C]/20"
                    />
                  </div>
                </div>

                <div className="space-y-1.5">
                  <label htmlFor="contact-message" className="block text-xs font-semibold text-[#262626]">
                    Message <span className="text-rose-500">*</span>
                  </label>
                  <textarea
                    id="contact-message"
                    required
                    rows={5}
                    value={message}
                    onChange={(e) => setMessage(e.target.value)}
                    placeholder="Describe your order issue, product question, or return details..."
                    className="w-full px-3.5 py-2.5 rounded-[6px] bg-white border border-[#D4D4D4] text-sm text-[#262626] placeholder:text-[#94A3B8] focus:outline-none focus:border-[#007D9C] focus:ring-2 focus:ring-[#007D9C]/20 resize-none"
                  />
                </div>

                <button
                  type="submit"
                  disabled={isSubmitting}
                  className="w-full sm:w-auto px-6 py-2.5 rounded-[6px] bg-[#007D9C] hover:bg-[#00637C] text-white text-sm font-semibold transition-colors inline-flex items-center justify-center gap-2 cursor-pointer disabled:opacity-60 font-heading"
                >
                  <Send className="w-4 h-4" aria-hidden="true" />
                  <span>{isSubmitting ? 'Submitting...' : 'Submit Inquiry'}</span>
                </button>
              </form>
            )}
          </section>

          {/* Self-Service Help Topics (5 cols) */}
          <aside className="lg:col-span-5">
            <div className="bg-white rounded-[10px] border border-[#ECECEC] p-6 space-y-4">
              <div className="flex items-center gap-2">
                <HelpCircle className="w-5 h-5 text-[#007D9C]" aria-hidden="true" />
                <h2 className="text-lg font-bold text-[#262626] font-heading">
                  Quick Answers
                </h2>
              </div>
              <p className="text-xs text-[#737373] font-body">
                Common policy and order topics you can check right away:
              </p>

              <div className="space-y-2.5 pt-1">
                <Link
                  href="/account/orders"
                  className="block p-3.5 rounded-lg bg-[#FAFAFA] hover:bg-[#E6F7FB] border border-[#ECECEC] hover:border-[#007D9C]/30 transition-colors group"
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-sm font-semibold text-[#262626] group-hover:text-[#007D9C] font-heading">
                      Track My Delivery
                    </span>
                    <ArrowRight className="w-4 h-4 text-[#737373] group-hover:text-[#007D9C] shrink-0" aria-hidden="true" />
                  </div>
                  <p className="text-xs text-[#737373] mt-0.5 font-body">
                    View live GHN status updates inside your Orders page.
                  </p>
                </Link>

                <Link
                  href="/return-policy"
                  className="block p-3.5 rounded-lg bg-[#FAFAFA] hover:bg-[#E6F7FB] border border-[#ECECEC] hover:border-[#007D9C]/30 transition-colors group"
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-sm font-semibold text-[#262626] group-hover:text-[#007D9C] font-heading">
                      30-Day Return Policy
                    </span>
                    <ArrowRight className="w-4 h-4 text-[#737373] group-hover:text-[#007D9C] shrink-0" aria-hidden="true" />
                  </div>
                  <p className="text-xs text-[#737373] mt-0.5 font-body">
                    Eligibility, return shipping, and refund processing steps.
                  </p>
                </Link>

                <Link
                  href="/shipping-policy"
                  className="block p-3.5 rounded-lg bg-[#FAFAFA] hover:bg-[#E6F7FB] border border-[#ECECEC] hover:border-[#007D9C]/30 transition-colors group"
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-sm font-semibold text-[#262626] group-hover:text-[#007D9C] font-heading">
                      Delivery Times &amp; Rates
                    </span>
                    <ArrowRight className="w-4 h-4 text-[#737373] group-hover:text-[#007D9C] shrink-0" aria-hidden="true" />
                  </div>
                  <p className="text-xs text-[#737373] mt-0.5 font-body">
                    Shipping fees, free-shipping threshold, and regional timelines.
                  </p>
                </Link>
              </div>

              <div className="pt-2 border-t border-[#F0F0F0]">
                <Link
                  href="/faq"
                  className="inline-flex items-center gap-1.5 text-sm font-semibold text-[#007D9C] hover:underline font-heading"
                >
                  <span>Browse Help Center</span>
                  <ArrowRight className="w-4 h-4" aria-hidden="true" />
                </Link>
              </div>
            </div>
          </aside>
        </div>
      </div>
    </div>
  )
}
