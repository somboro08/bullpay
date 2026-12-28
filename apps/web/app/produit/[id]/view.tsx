'use client';

import {FormEvent, useState} from 'react';
import {PaymentStatus, PhoneField, Rails, useRails} from '../../../components/ui';
import {api, money, Payment} from '../../../lib/api';

interface Variant {id: string; name: string; price_minor: number; stock: number}
export interface ProductData {
  merchant_name: string;
  catalog: {id: string; name: string};
  product: {id: string; title: string; description: string; images: string[] | null; price_minor: number; currency: string; stock: number; variants: Variant[] | null};
}

export function ProductView({data}: {data: ProductData}) {
  const {product, catalog, merchant_name} = data;
  const variants = product.variants ?? [];
  const [variantId, setVariantId] = useState(variants.find(v => v.stock > 0)?.id ?? '');
  const [quantity, setQuantity] = useState(1);
  const [photo, setPhoto] = useState(0);
  const [phone, setPhone] = useState('+229');
  const [payment, setPayment] = useState<Payment>();
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const rails = useRails();

  const variant = variants.find(v => v.id === variantId);
  const price = variant?.price_minor || product.price_minor;
  const stock = variants.length ? variant?.stock ?? 0 : product.stock;
  const images = product.images ?? [];

  async function order(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError('');
    try {
      const out = await api<{payment: Payment}>('/v1/public/orders', {
        method: 'POST',
        body: {catalog_id: catalog.id, phone, rail: rails.rail, items: [{product_id: product.id, variant_id: variant?.id ?? '', quantity}]},
      });
      setPayment(out.payment);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  if (payment) {
    return (
      <main className="page"><section className="card"><PaymentStatus initial={payment} /></section></main>
    );
  }
  return (
    <main className="product">
      {images.length > 0 && (
        <div>
          <div className="gallery" onScroll={e => setPhoto(Math.round(e.currentTarget.scrollLeft / e.currentTarget.clientWidth))}>
            {images.map((src, i) => <img key={src} src={src} alt={`${product.title}, photo ${i + 1}`} />)}
          </div>
          {images.length > 1 && <p className="muted center">{photo + 1} / {images.length}</p>}
        </div>
      )}
      <form className="card stack" onSubmit={order}>
        <p className="muted">{merchant_name}</p>
        <h1>{product.title}</h1>
        <p className="amount">{money(price, product.currency)}</p>
        {product.description && <p className="description">{product.description}</p>}
        {variants.length > 0 && (
          <div className="row" role="group" aria-label="Choisissez un modèle">
            {variants.map(v => (
              <button key={v.id} type="button" className={`btn ${v.id === variantId ? '' : 'soft'}`} disabled={v.stock === 0}
                aria-pressed={v.id === variantId} onClick={() => { setVariantId(v.id); setQuantity(1); }}>
                {v.name}
              </button>
            ))}
          </div>
        )}
        {stock > 0 ? (
          <>
            <div className="row">
              <button type="button" className="btn soft step" aria-label="Retirer un" disabled={quantity <= 1} onClick={() => setQuantity(quantity - 1)}>−</button>
              <span className="who grow center">{quantity}</span>
              <button type="button" className="btn soft step" aria-label="Ajouter un" disabled={quantity >= stock} onClick={() => setQuantity(quantity + 1)}>+</button>
            </div>
            <PhoneField value={phone} onChange={setPhone} />
            <Rails {...rails} />
            <button className="btn" disabled={busy || phone.length < 9}>{busy ? 'Envoi…' : `Payer ${money(price * quantity, product.currency)}`}</button>
          </>
        ) : (
          <p className="error">Épuisé</p>
        )}
        {error && <p className="error">{error}</p>}
        <a href={`/c/${catalog.id}`}>Voir toute la boutique : {catalog.name}</a>
      </form>
    </main>
  );
}
