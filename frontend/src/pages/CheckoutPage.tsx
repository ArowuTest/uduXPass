/*
 * uduXPass Design System — Afro-Premium Dark
 * CheckoutPage: Amber (#F59E0B) + Deep Navy (#0f1729)
 * Order summary, customer info, payment method, 10-min countdown
 */
import React, { useState, useEffect } from 'react';
import { useNavigate } from 'react-router-dom';
import LoadingSpinner from '../components/ui/LoadingSpinner';
import { useCart } from '../contexts/CartContext';
import { useAuth } from '../contexts/AuthContext';
import { ordersAPI, paymentsAPI, eventsAPI } from '../services/api';
import { CreateOrderData, PaymentMethod } from '../types/api';
import { formatCurrency } from '../lib/utils';
import { 
  CreditCard, 
  Smartphone, 
  Clock, 
  Trash2, 
  Plus, 
  Minus,
  ShieldCheck,
  ArrowLeft,
  Ticket,
  RefreshCw
} from 'lucide-react';
import { motion } from 'framer-motion';

interface CustomerInfo {
  firstName: string;
  lastName: string;
  email: string;
  phone: string;
}

const CheckoutPage: React.FC = () => {
  const { items, updateQuantity, removeItem, getTotalPrice, clearCart } = useCart();
  const { user } = useAuth();
  const navigate = useNavigate();
  
  const [event, setEvent] = useState<any>(null);
  const [availablePaymentMethods, setAvailablePaymentMethods] = useState<PaymentMethod[]>(['paystack', 'momo']);
  const [paymentMethod, setPaymentMethod] = useState<PaymentMethod>('paystack');
  const [isProcessing, setIsProcessing] = useState<boolean>(false);
  const [timeLeft, setTimeLeft] = useState<number>(600);
  const [customerInfo, setCustomerInfo] = useState<CustomerInfo>({
    firstName: (user as any)?.first_name || '',
    lastName: (user as any)?.last_name || '',
    email: user?.email || '',
    phone: (user as any)?.phone || ''
  });
  const [errors, setErrors] = useState<Partial<CustomerInfo>>({});
  const [purchaseCompleted, setPurchaseCompleted] = useState(false);
  useEffect(() => {
    if (items.length === 0 && !purchaseCompleted) {
      navigate('/events');
      return;
    }

    const fetchEventDetails = async () => {
      if (items.length > 0) {
        try {
          const response = await eventsAPI.getById(items[0].eventId);
          if (response.success && response.data) {
            const eventData = (response.data as any).event || response.data;
            setEvent(eventData);
            const methods: PaymentMethod[] = [];
            if (eventData.enable_momo !== false) methods.push('momo');
            if (eventData.enable_paystack !== false) methods.push('paystack');
            setAvailablePaymentMethods(methods.length > 0 ? methods : ['paystack', 'momo']);
            if (methods.length > 0) setPaymentMethod(methods[0]);
          }
        } catch (error) {
          console.error('Failed to fetch event details:', error);
        }
      }
    };
    
    fetchEventDetails();
  }, [items, navigate, purchaseCompleted]);

  useEffect(() => {
    const timer = setInterval(() => {
      setTimeLeft(prev => {
        if (prev <= 1) {
          clearInterval(timer);
          navigate('/events');
          return 0;
        }
        return prev - 1;
      });
    }, 1000);
    return () => clearInterval(timer);
  }, [navigate]);

  const formatTime = (seconds: number): string => {
    const minutes = Math.floor(seconds / 60);
    const remainingSeconds = seconds % 60;
    return `${minutes}:${remainingSeconds.toString().padStart(2, '0')}`;
  };

  const validateForm = (): boolean => {
    const newErrors: Partial<CustomerInfo> = {};
    if (!customerInfo.firstName.trim()) newErrors.firstName = 'First name is required';
    if (!customerInfo.lastName.trim()) newErrors.lastName = 'Last name is required';
    if (!customerInfo.email.trim()) {
      newErrors.email = 'Email is required';
    } else if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(customerInfo.email)) {
      newErrors.email = 'Please enter a valid email';
    }
    if (!customerInfo.phone.trim()) {
      newErrors.phone = 'Phone number is required';
    } else if (!/^\+?[\d\s\-()]+$/.test(customerInfo.phone)) {
      newErrors.phone = 'Please enter a valid phone number';
    }
    setErrors(newErrors);
    return Object.keys(newErrors).length === 0;
  };

  const handleInputChange = (field: keyof CustomerInfo, value: string): void => {
    setCustomerInfo(prev => ({ ...prev, [field]: value }));
    if (errors[field]) {
      setErrors(prev => ({ ...prev, [field]: undefined }));
    }
  };

  const handleQuantityChange = (itemId: string, newQuantity: number): void => {
    if (newQuantity <= 0) {
      removeItem(itemId);
    } else {
      updateQuantity(itemId, newQuantity);
    }
  };

  const handleCheckout = async (): Promise<void> => {
    if (!validateForm()) return;

    setIsProcessing(true);

    try {
      const orderData: CreateOrderData = {
        event_id: items[0].eventId,
        customer_info: {
          first_name: customerInfo.firstName,
          last_name: customerInfo.lastName,
          email: customerInfo.email,
          phone: customerInfo.phone
        },
        order_lines: items.map(item => ({
          ticket_tier_id: item.ticketTier.id,
          quantity: item.quantity
        })),
        payment_method: paymentMethod
      };

      const orderResponse = await ordersAPI.create(orderData);
      
      if (!orderResponse.success || !orderResponse.data) {
        throw new Error(orderResponse.error || 'Failed to create order');
      }

      // apiRequest wraps the full JSON body as `data`
      // Backend JSON: { data: { order: {...}, order_lines: [...], payment_error: "..." }, success: true }
      // So: orderResponse.data = { data: { order: {...}, ... }, success: true }
      // Correct path: orderResponse.data.data.order
      const rawResponse = orderResponse.data as any;
      const responseData = rawResponse.data || rawResponse;
      const order = responseData.order || responseData;
      
      if (!order.id) {
        throw new Error('Invalid order response: missing order ID');
      }

      if (responseData.payment_error) {
        console.warn('Payment initiation warning:', responseData.payment_error);
      }

      // Initiate payment
      const paymentResponse = await paymentsAPI.initiate({
        order_id: order.id,
        payment_method: paymentMethod,
        return_url: `${window.location.origin}/order-confirmation/${order.id}`
      });

      // Set purchaseCompleted=true BEFORE clearing cart so the empty-cart useEffect
      // does NOT redirect to /events and override our navigation
      setPurchaseCompleted(true);

      if (paymentResponse.success && paymentResponse.data) {
        const payment = paymentResponse.data as any;
        if (payment.payment_url) {
          clearCart();
          window.location.href = payment.payment_url;
        } else {
          clearCart();
          navigate(`/order-confirmation/${order.id}`);
        }
      } else {
        // Payment initiation failed but order was created - go to confirmation anyway
        console.warn('Payment initiation failed, redirecting to confirmation:', paymentResponse.error);
        clearCart();
        navigate(`/order-confirmation/${order.id}`);
      }

    } catch (error) {
      console.error('Checkout failed:', error);
      const errorMessage = error instanceof Error ? error.message : 'Checkout failed. Please try again.';
      alert(errorMessage);
    } finally {
      setIsProcessing(false);
    }
  };

  const totalPrice = getTotalPrice();
  const serviceFeeRate = event?.service_fee_percentage ?? 5;
  const serviceFee = Math.round(totalPrice * serviceFeeRate / 100);
  const grandTotal = totalPrice + serviceFee;
  const isUrgent = timeLeft < 120;

  if (items.length === 0) {
    return (
      <div className="min-h-screen flex items-center justify-center" style={{ background: 'var(--bg-primary)' }}>
        <div className="text-center">
          <Ticket className="h-20 w-20 mx-auto mb-6" style={{ color: 'var(--text-muted)' }} />
          <h2 className="text-2xl font-bold mb-3" style={{ color: 'var(--text-primary)' }}>Your cart is empty</h2>
          <p className="mb-8" style={{ color: 'var(--text-secondary)' }}>Add some tickets to get started</p>
          <a href="/events" className="btn-amber inline-flex items-center gap-2">Browse Events</a>
        </div>
      </div>
    );
  }

  return (
    <div className="min-h-screen py-10 px-4" style={{ background: 'var(--bg-primary)' }}>
      <div className="max-w-4xl mx-auto">
        {/* Header */}
        <motion.div
          initial={{ opacity: 0, y: 20 }}
          animate={{ opacity: 1, y: 0 }}
          className="mb-8"
        >
          <button
            onClick={() => navigate(-1)}
            className="flex items-center gap-2 mb-6 text-sm transition-colors"
            style={{ color: 'var(--text-secondary)' }}
            onMouseEnter={e => (e.currentTarget.style.color = 'var(--brand-amber)')}
            onMouseLeave={e => (e.currentTarget.style.color = 'var(--text-secondary)')}
          >
            <ArrowLeft className="h-4 w-4" /> Back
          </button>
          
          <div className="flex items-center justify-between">
            <h1 className="text-4xl font-bold" style={{ color: 'var(--text-primary)', fontFamily: 'Syne, sans-serif' }}>
              Checkout
            </h1>
            
            {/* Countdown Timer */}
            <div className={`flex items-center gap-2 px-4 py-2 rounded-xl text-sm font-semibold transition-colors ${isUrgent ? 'animate-pulse-amber' : ''}`}
              style={{ 
                background: isUrgent ? 'rgba(239,68,68,0.15)' : 'rgba(245,158,11,0.1)',
                color: isUrgent ? '#EF4444' : 'var(--brand-amber)',
                border: `1px solid ${isUrgent ? 'rgba(239,68,68,0.3)' : 'rgba(245,158,11,0.2)'}`
              }}>
              <Clock className="h-4 w-4" />
              <span>Time left: {formatTime(timeLeft)}</span>
            </div>
          </div>
        </motion.div>

        <div className="grid grid-cols-1 lg:grid-cols-3 gap-6">
          {/* Left: Order Summary + Customer Info */}
          <div className="lg:col-span-2 space-y-6">
            {/* Cart Items */}
            <motion.div
              initial={{ opacity: 0, y: 20 }}
              animate={{ opacity: 1, y: 0 }}
              transition={{ delay: 0.1 }}
              className="brand-card p-6"
            >
              <h3 className="text-sm font-semibold uppercase tracking-widest mb-4" 
                style={{ color: 'var(--brand-amber)' }}>
                Order Summary
              </h3>
              <div className="space-y-4">
                {items.map((item) => (
                  <div key={item.id} 
                    className="flex items-center justify-between p-4 rounded-xl"
                    style={{ background: 'rgba(255,255,255,0.04)', border: '1px solid rgba(255,255,255,0.06)' }}>
                    <div className="flex-1 min-w-0">
                      <p className="font-semibold truncate" style={{ color: 'var(--text-primary)' }}>
                        {event?.name || 'Event'}
                      </p>
                      <p className="text-sm mt-0.5" style={{ color: 'var(--text-secondary)' }}>
                        {item.ticketTier.name}
                      </p>
                      <p className="text-lg font-bold mt-1" style={{ color: 'var(--brand-amber)' }}>
                        {formatCurrency(item.ticketTier.price)}
                      </p>
                    </div>
                    
                    <div className="flex items-center gap-3 ml-4">
                      {/* Quantity controls */}
                      <div className="flex items-center gap-2">
                        <button
                          onClick={() => handleQuantityChange(item.id, item.quantity - 1)}
                          className="w-8 h-8 rounded-lg flex items-center justify-center transition-colors"
                          style={{ 
                            background: 'rgba(255,255,255,0.08)', 
                            color: 'var(--text-secondary)',
                            border: '1px solid rgba(255,255,255,0.1)'
                          }}
                        >
                          <Minus className="h-3 w-3" />
                        </button>
                        <span className="w-6 text-center font-semibold" style={{ color: 'var(--text-primary)' }}>
                          {item.quantity}
                        </span>
                        <button
                          onClick={() => handleQuantityChange(item.id, item.quantity + 1)}
                          className="w-8 h-8 rounded-lg flex items-center justify-center transition-colors"
                          style={{ 
                            background: 'rgba(255,255,255,0.08)', 
                            color: 'var(--text-secondary)',
                            border: '1px solid rgba(255,255,255,0.1)'
                          }}
                        >
                          <Plus className="h-3 w-3" />
                        </button>
                      </div>
                      
                      <button
                        onClick={() => removeItem(item.id)}
                        className="w-8 h-8 rounded-lg flex items-center justify-center transition-colors"
                        style={{ color: '#EF4444', background: 'rgba(239,68,68,0.1)' }}
                      >
                        <Trash2 className="h-4 w-4" />
                      </button>
                    </div>
                  </div>
                ))}
              </div>
            </motion.div>

            {/* Customer Information */}
            <motion.div
              initial={{ opacity: 0, y: 20 }}
              animate={{ opacity: 1, y: 0 }}
              transition={{ delay: 0.2 }}
              className="brand-card p-6"
            >
              <h3 className="text-sm font-semibold uppercase tracking-widest mb-6" 
                style={{ color: 'var(--brand-amber)' }}>
                Customer Information
              </h3>
              <div className="space-y-4">
                <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                  <div>
                    <label className="block text-sm font-medium mb-2" style={{ color: 'var(--text-secondary)' }}>
                      First Name *
                    </label>
                    <input
                      id="firstName"
                      type="text"
                      value={customerInfo.firstName}
                      onChange={(e) => handleInputChange('firstName', e.target.value)}
                      className="brand-input"
                      style={errors.firstName ? { borderColor: '#EF4444' } : {}}
                      placeholder="Chidi"
                    />
                    {errors.firstName && (
                      <p className="text-xs mt-1" style={{ color: '#EF4444' }}>{errors.firstName}</p>
                    )}
                  </div>
                  
                  <div>
                    <label className="block text-sm font-medium mb-2" style={{ color: 'var(--text-secondary)' }}>
                      Last Name *
                    </label>
                    <input
                      id="lastName"
                      type="text"
                      value={customerInfo.lastName}
                      onChange={(e) => handleInputChange('lastName', e.target.value)}
                      className="brand-input"
                      style={errors.lastName ? { borderColor: '#EF4444' } : {}}
                      placeholder="Nwachukwu"
                    />
                    {errors.lastName && (
                      <p className="text-xs mt-1" style={{ color: '#EF4444' }}>{errors.lastName}</p>
                    )}
                  </div>
                </div>
                
                <div>
                  <label className="block text-sm font-medium mb-2" style={{ color: 'var(--text-secondary)' }}>
                    Email *
                  </label>
                  <input
                    id="email"
                    type="email"
                    value={customerInfo.email}
                    onChange={(e) => handleInputChange('email', e.target.value)}
                    className="brand-input"
                    style={errors.email ? { borderColor: '#EF4444' } : {}}
                    placeholder="you@example.com"
                  />
                  {errors.email && (
                    <p className="text-xs mt-1" style={{ color: '#EF4444' }}>{errors.email}</p>
                  )}
                </div>
                
                <div>
                  <label className="block text-sm font-medium mb-2" style={{ color: 'var(--text-secondary)' }}>
                    Phone Number *
                  </label>
                  <input
                    id="phone"
                    type="tel"
                    value={customerInfo.phone}
                    onChange={(e) => handleInputChange('phone', e.target.value)}
                    className="brand-input"
                    style={errors.phone ? { borderColor: '#EF4444' } : {}}
                    placeholder="+234 800 000 0000"
                  />
                  {errors.phone && (
                    <p className="text-xs mt-1" style={{ color: '#EF4444' }}>{errors.phone}</p>
                  )}
                </div>
              </div>
            </motion.div>
          </div>

          {/* Right: Payment + Total */}
          <div className="space-y-6">
            {/* Payment Method */}
            <motion.div
              initial={{ opacity: 0, y: 20 }}
              animate={{ opacity: 1, y: 0 }}
              transition={{ delay: 0.3 }}
              className="brand-card p-6"
            >
              <h3 className="text-sm font-semibold uppercase tracking-widest mb-4" 
                style={{ color: 'var(--brand-amber)' }}>
                Payment Method
              </h3>
              <div className="space-y-3">
                {availablePaymentMethods.includes('paystack') && (
                  <label className="flex items-center gap-3 p-3 rounded-xl cursor-pointer transition-colors"
                    style={{ 
                      background: paymentMethod === 'paystack' ? 'rgba(245,158,11,0.1)' : 'rgba(255,255,255,0.04)',
                      border: `1px solid ${paymentMethod === 'paystack' ? 'rgba(245,158,11,0.3)' : 'rgba(255,255,255,0.06)'}` 
                    }}>
                    <input
                      type="radio"
                      name="paymentMethod"
                      value="paystack"
                      checked={paymentMethod === 'paystack'}
                      onChange={(e) => setPaymentMethod(e.target.value as PaymentMethod)}
                      style={{ accentColor: 'var(--brand-amber)' }}
                    />
                    <CreditCard className="h-5 w-5" style={{ color: 'var(--brand-amber)' }} />
                    <span className="font-medium" style={{ color: 'var(--text-primary)' }}>
                      Card Payment (Paystack)
                    </span>
                  </label>
                )}
                
                {availablePaymentMethods.includes('momo') && (
                  <label className="flex items-center gap-3 p-3 rounded-xl cursor-pointer transition-colors"
                    style={{ 
                      background: paymentMethod === 'momo' ? 'rgba(245,158,11,0.1)' : 'rgba(255,255,255,0.04)',
                      border: `1px solid ${paymentMethod === 'momo' ? 'rgba(245,158,11,0.3)' : 'rgba(255,255,255,0.06)'}` 
                    }}>
                    <input
                      type="radio"
                      name="paymentMethod"
                      value="momo"
                      checked={paymentMethod === 'momo'}
                      onChange={(e) => setPaymentMethod(e.target.value as PaymentMethod)}
                      style={{ accentColor: 'var(--brand-amber)' }}
                    />
                    <Smartphone className="h-5 w-5" style={{ color: 'var(--brand-amber)' }} />
                    <span className="font-medium" style={{ color: 'var(--text-primary)' }}>
                      Mobile Money
                    </span>
                  </label>
                )}
                
                {availablePaymentMethods.length === 0 && (
                  <p className="text-sm" style={{ color: 'var(--text-muted)' }}>
                    No payment methods available for this event.
                  </p>
                )}
              </div>
            </motion.div>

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
              <div className="space-y-3 mb-6">
                <div className="flex justify-between text-sm" style={{ color: 'var(--text-secondary)' }}>
                  <span>Subtotal</span>
                  <span>{formatCurrency(totalPrice)}</span>
                </div>
                <div className="flex justify-between text-sm" style={{ color: 'var(--text-secondary)' }}>
                  <span>Service Fee ({serviceFeeRate}%)</span>
                  <span>{formatCurrency(serviceFee)}</span>
                </div>
                <div className="brand-divider" />
                <div className="flex justify-between font-bold text-xl">
                  <span style={{ color: 'var(--text-primary)' }}>Total</span>
                  <span style={{ color: 'var(--brand-amber)' }}>{formatCurrency(grandTotal)}</span>
                </div>
              </div>
              
              <button
                onClick={handleCheckout}
                disabled={isProcessing}
                className="btn-amber w-full flex items-center justify-center gap-2"
                style={isProcessing ? { opacity: 0.7, cursor: 'not-allowed' } : {}}
              >
                {isProcessing ? (
                  <><RefreshCw className="h-5 w-5 animate-spin" /> Processing...</>
                ) : (
                  <><ShieldCheck className="h-5 w-5" /> Complete Purchase</>
                )}
              </button>
              
              <p className="text-xs text-center mt-3" style={{ color: 'var(--text-muted)' }}>
                <ShieldCheck className="h-3 w-3 inline mr-1" />
                Secure payment powered by {paymentMethod === 'paystack' ? 'Paystack' : 'MTN MoMo'}
              </p>
            </motion.div>
          </div>
        </div>
      </div>
    </div>
  );
};

export default CheckoutPage;
