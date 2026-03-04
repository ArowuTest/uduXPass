/*
 * uduXPass Design System — Afro-Premium Dark
 * OrderConfirmationPage: Amber (#F59E0B) + Deep Navy (#0f1729)
 * Shows order status, event details, ticket download actions
 */
import React, { useState, useEffect } from 'react';
import { useParams, Link } from 'react-router-dom';
import LoadingSpinner from '../components/ui/LoadingSpinner';
import { ordersAPI, ticketsAPI } from '../services/api';
import { Order, Ticket } from '../types/api';
import { formatCurrency, formatDateTime } from '../lib/utils';
import { 
  CheckCircle, 
  XCircle, 
  Clock, 
  Download, 
  Mail, 
  Ticket as TicketIcon,
  Calendar,
  MapPin,
  User,
  ArrowRight,
  RefreshCw
} from 'lucide-react';
import { motion } from 'framer-motion';

const OrderConfirmationPage: React.FC = () => {
  const { orderId } = useParams<{ orderId: string }>();
  const [order, setOrder] = useState<Order | null>(null);
  const [tickets, setTickets] = useState<Ticket[]>([]);
  const [isLoading, setIsLoading] = useState<boolean>(true);
  const [isDownloading, setIsDownloading] = useState<boolean>(false);

  useEffect(() => {
    if (orderId) {
      loadOrderDetails();
    }
  }, [orderId]);

  const loadOrderDetails = async (): Promise<void> => {
    if (!orderId) return;
    
    try {
      const [orderResponse, ticketsResponse] = await Promise.all([
        ordersAPI.getById(orderId),
        ticketsAPI.getUserTickets({ order_id: orderId })
      ]);

      if (orderResponse.success && orderResponse.data) {
        // apiRequest wraps full JSON body as `data`
        // Backend: { data: { order: {...}, ... }, success: true }
        // So orderResponse.data = { data: { order: {...}, ... }, success: true }
        const rawRes = orderResponse.data as any;
        const resData = rawRes.data || rawRes;
        setOrder(resData.order || resData);
      }

      if (ticketsResponse.success && ticketsResponse.data) {
        const tData = ticketsResponse.data as any;
        setTickets(tData.data || tData || []);
      }
    } catch (error) {
      console.error('Failed to load order details:', error);
    } finally {
      setIsLoading(false);
    }
  };

  const handleDownloadTickets = async (): Promise<void> => {
    if (!tickets.length) return;
    
    setIsDownloading(true);
    try {
      for (const ticket of tickets) {
        const response = await ticketsAPI.downloadTicket(ticket.id);
        if (response.success) {
          console.log('Ticket downloaded:', ticket.id);
        }
      }
    } catch (error) {
      console.error('Failed to download tickets:', error);
    } finally {
      setIsDownloading(false);
    }
  };

  const handleResendTickets = async (): Promise<void> => {
    if (!tickets.length) return;
    
    try {
      for (const ticket of tickets) {
        await ticketsAPI.resendTicket(ticket.id);
      }
      alert('Tickets have been resent to your email!');
    } catch (error) {
      console.error('Failed to resend tickets:', error);
      alert('Failed to resend tickets. Please try again.');
    }
  };

  const getStatusConfig = (status: string) => {
    switch (status) {
      case 'paid':
      case 'confirmed':
        return {
          icon: <CheckCircle className="h-16 w-16 text-emerald-400" />,
          title: 'Payment Successful!',
          message: 'Your order is confirmed and your tickets are ready.',
          badgeClass: 'badge-success',
          glowClass: 'shadow-[0_0_40px_rgba(16,185,129,0.2)]'
        };
      case 'pending':
        return {
          icon: <Clock className="h-16 w-16 text-amber-400" />,
          title: 'Payment Pending',
          message: 'We are processing your payment. This may take a few moments.',
          badgeClass: 'badge-amber',
          glowClass: 'shadow-[0_0_40px_rgba(245,158,11,0.2)]'
        };
      case 'cancelled':
        return {
          icon: <XCircle className="h-16 w-16 text-red-400" />,
          title: 'Order Cancelled',
          message: 'This order has been cancelled.',
          badgeClass: 'badge-error',
          glowClass: 'shadow-[0_0_40px_rgba(239,68,68,0.15)]'
        };
      case 'expired':
        return {
          icon: <XCircle className="h-16 w-16 text-red-400" />,
          title: 'Order Expired',
          message: 'This order has expired. Please create a new order.',
          badgeClass: 'badge-error',
          glowClass: 'shadow-[0_0_40px_rgba(239,68,68,0.15)]'
        };
      default:
        return {
          icon: <Clock className="h-16 w-16 text-slate-400" />,
          title: 'Processing Order',
          message: 'Please contact support if this persists.',
          badgeClass: '',
          glowClass: ''
        };
    }
  };

  if (isLoading) {
    return (
      <div className="min-h-screen flex items-center justify-center" style={{ background: 'var(--bg-primary)' }}>
        <div className="text-center">
          <LoadingSpinner />
          <p className="mt-4" style={{ color: 'var(--text-secondary)' }}>Loading your order...</p>
        </div>
      </div>
    );
  }

  if (!order) {
    return (
      <div className="min-h-screen flex items-center justify-center" style={{ background: 'var(--bg-primary)' }}>
        <div className="text-center max-w-md mx-auto px-6">
          <XCircle className="h-20 w-20 text-red-400 mx-auto mb-6" />
          <h2 className="text-2xl font-bold mb-3" style={{ color: 'var(--text-primary)' }}>Order Not Found</h2>
          <p className="mb-8" style={{ color: 'var(--text-secondary)' }}>
            The order you're looking for doesn't exist or has been removed.
          </p>
          <Link to="/events" className="btn-amber inline-flex items-center gap-2">
            Browse Events <ArrowRight className="h-4 w-4" />
          </Link>
        </div>
      </div>
    );
  }

  const statusConfig = getStatusConfig(order.status);

  return (
    <div className="min-h-screen py-12 px-4" style={{ background: 'var(--bg-primary)' }}>
      <div className="max-w-4xl mx-auto">
        {/* Status Hero */}
        <motion.div
          initial={{ opacity: 0, y: 30 }}
          animate={{ opacity: 1, y: 0 }}
          className={`text-center mb-12 p-10 rounded-2xl border ${statusConfig.glowClass}`}
          style={{ 
            background: 'var(--bg-elevated)', 
            borderColor: 'var(--border-color)' 
          }}
        >
          <div className="flex justify-center mb-6">
            {statusConfig.icon}
          </div>
          <h1 className="text-4xl font-bold mb-3" style={{ color: 'var(--text-primary)', fontFamily: 'Syne, sans-serif' }}>
            {statusConfig.title}
          </h1>
          <p className="text-lg mb-4" style={{ color: 'var(--text-secondary)' }}>
            {statusConfig.message}
          </p>
          <div className="inline-flex items-center gap-2 px-4 py-2 rounded-full text-sm font-mono"
            style={{ 
              background: 'rgba(245,158,11,0.1)', 
              color: 'var(--brand-amber)',
              border: '1px solid rgba(245,158,11,0.2)'
            }}>
            Order #{order.code}
          </div>
        </motion.div>

        <div className="grid grid-cols-1 lg:grid-cols-3 gap-6">
          {/* Left: Order Details */}
          <div className="lg:col-span-2 space-y-6">
            {/* Event Information */}
            {order.event && (
              <motion.div
                initial={{ opacity: 0, y: 20 }}
                animate={{ opacity: 1, y: 0 }}
                transition={{ delay: 0.1 }}
                className="brand-card p-6"
              >
                <h3 className="text-sm font-semibold uppercase tracking-widest mb-4" 
                  style={{ color: 'var(--brand-amber)' }}>
                  Event Details
                </h3>
                <h2 className="text-2xl font-bold mb-4" style={{ color: 'var(--text-primary)', fontFamily: 'Syne, sans-serif' }}>
                  {order.event.name}
                </h2>
                <div className="space-y-3">
                  <div className="flex items-center gap-3" style={{ color: 'var(--text-secondary)' }}>
                    <Calendar className="h-5 w-5 flex-shrink-0" style={{ color: 'var(--brand-amber)' }} />
                    <span>{formatDateTime(order.event.event_date)}</span>
                  </div>
                  <div className="flex items-center gap-3" style={{ color: 'var(--text-secondary)' }}>
                    <MapPin className="h-5 w-5 flex-shrink-0" style={{ color: 'var(--brand-amber)' }} />
                    <span>{order.event.venue_name}, {order.event.venue_city}</span>
                  </div>
                </div>
              </motion.div>
            )}

            {/* Order Items */}
            <motion.div
              initial={{ opacity: 0, y: 20 }}
              animate={{ opacity: 1, y: 0 }}
              transition={{ delay: 0.2 }}
              className="brand-card p-6"
            >
              <h3 className="text-sm font-semibold uppercase tracking-widest mb-4" 
                style={{ color: 'var(--brand-amber)' }}>
                Order Items
              </h3>
              <div className="space-y-3">
                {order.order_lines?.map((line) => (
                  <div key={line.id} 
                    className="flex justify-between items-center p-4 rounded-xl"
                    style={{ background: 'rgba(255,255,255,0.04)', border: '1px solid rgba(255,255,255,0.06)' }}>
                    <div>
                      <p className="font-semibold" style={{ color: 'var(--text-primary)' }}>
                        {line.ticket_tier?.name || 'Ticket'}
                      </p>
                      <p className="text-sm mt-1" style={{ color: 'var(--text-muted)' }}>
                        {line.quantity} × {formatCurrency(line.unit_price)}
                      </p>
                    </div>
                    <p className="font-bold text-lg" style={{ color: 'var(--brand-amber)' }}>
                      {formatCurrency(line.total_price)}
                    </p>
                  </div>
                ))}
              </div>
            </motion.div>

            {/* Customer Information */}
            <motion.div
              initial={{ opacity: 0, y: 20 }}
              animate={{ opacity: 1, y: 0 }}
              transition={{ delay: 0.3 }}
              className="brand-card p-6"
            >
              <h3 className="text-sm font-semibold uppercase tracking-widest mb-4" 
                style={{ color: 'var(--brand-amber)' }}>
                Customer Information
              </h3>
              <div className="space-y-3">
                <div className="flex items-center gap-3" style={{ color: 'var(--text-secondary)' }}>
                  <User className="h-5 w-5 flex-shrink-0" style={{ color: 'var(--brand-amber)' }} />
                  <span>{order.customer_first_name} {order.customer_last_name}</span>
                </div>
                <div className="flex items-center gap-3" style={{ color: 'var(--text-secondary)' }}>
                  <Mail className="h-5 w-5 flex-shrink-0" style={{ color: 'var(--brand-amber)' }} />
                  <span>{order.customer_email}</span>
                </div>
                {order.customer_phone && (
                  <div className="flex items-center gap-3" style={{ color: 'var(--text-secondary)' }}>
                    <span className="h-5 w-5 flex-shrink-0 text-center text-sm" style={{ color: 'var(--brand-amber)' }}>📱</span>
                    <span>{order.customer_phone}</span>
                  </div>
                )}
              </div>
            </motion.div>
          </div>

          {/* Right: Summary & Actions */}
          <div className="space-y-6">
            {/* Order Total */}
            <motion.div
              initial={{ opacity: 0, y: 20 }}
              animate={{ opacity: 1, y: 0 }}
              transition={{ delay: 0.4 }}
              className="brand-card p-6"
            >
              <h3 className="text-sm font-semibold uppercase tracking-widest mb-4" 
                style={{ color: 'var(--brand-amber)' }}>
                Order Total
              </h3>
              <div className="space-y-3">
                <div className="flex justify-between text-sm" style={{ color: 'var(--text-secondary)' }}>
                  <span>Subtotal</span>
                  <span>{formatCurrency(order.total_amount)}</span>
                </div>
                <div className="flex justify-between text-sm" style={{ color: 'var(--text-secondary)' }}>
                  <span>Service Fee</span>
                  <span>{formatCurrency(0)}</span>
                </div>
                <div className="brand-divider my-2" />
                <div className="flex justify-between font-bold text-xl">
                  <span style={{ color: 'var(--text-primary)' }}>Total</span>
                  <span style={{ color: 'var(--brand-amber)' }}>{formatCurrency(order.total_amount)}</span>
                </div>
                <div className="mt-2">
                  <span className={`badge-${order.status === 'paid' || order.status === 'confirmed' ? 'success' : order.status === 'pending' ? 'amber' : 'error'}`}>
                    {order.status.toUpperCase()}
                  </span>
                </div>
              </div>
            </motion.div>

            {/* Ticket Actions */}
            {(order.status === 'paid' || order.status === 'confirmed') && (
              <motion.div
                initial={{ opacity: 0, y: 20 }}
                animate={{ opacity: 1, y: 0 }}
                transition={{ delay: 0.5 }}
                className="brand-card p-6"
              >
                <h3 className="text-sm font-semibold uppercase tracking-widest mb-4" 
                  style={{ color: 'var(--brand-amber)' }}>
                  Your Tickets
                </h3>
                <div className="text-center mb-6">
                  <TicketIcon className="h-12 w-12 mx-auto mb-3" style={{ color: 'var(--brand-amber)' }} />
                  <p className="text-sm" style={{ color: 'var(--text-secondary)' }}>
                    {tickets.length} ticket{tickets.length !== 1 ? 's' : ''} ready
                  </p>
                </div>
                <div className="space-y-3">
                  <button
                    onClick={handleDownloadTickets}
                    disabled={isDownloading}
                    className="btn-amber w-full flex items-center justify-center gap-2"
                  >
                    {isDownloading ? (
                      <><RefreshCw className="h-4 w-4 animate-spin" /> Downloading...</>
                    ) : (
                      <><Download className="h-4 w-4" /> Download Tickets</>
                    )}
                  </button>
                  <button
                    onClick={handleResendTickets}
                    className="btn-ghost w-full flex items-center justify-center gap-2"
                  >
                    <Mail className="h-4 w-4" /> Resend to Email
                  </button>
                </div>
              </motion.div>
            )}

            {/* Navigation */}
            <motion.div
              initial={{ opacity: 0, y: 20 }}
              animate={{ opacity: 1, y: 0 }}
              transition={{ delay: 0.6 }}
              className="space-y-3"
            >
              <Link to="/events" 
                className="btn-ghost w-full flex items-center justify-center gap-2">
                Browse More Events <ArrowRight className="h-4 w-4" />
              </Link>
              <Link to="/profile" 
                className="w-full flex items-center justify-center gap-2 py-2 text-sm"
                style={{ color: 'var(--text-muted)' }}>
                View Order History
              </Link>
            </motion.div>
          </div>
        </div>
      </div>
    </div>
  );
};

export default OrderConfirmationPage;
