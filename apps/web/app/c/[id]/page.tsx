'use client';

import {useParams} from 'next/navigation';
import {FormEvent, useCallback, useEffect, useState} from 'react';
import {Brand, PaymentStatus, PhoneField, Rails, useRails} from '../../../components/ui';
import {api, money, Payment} from '../../../lib/api';

interface Variant {id: string; name: string; price_minor: number; stock: number}
interface Product {id: string; title: string; description: string; images: string[] | null; price_minor: number; currency: string; stock: number; variants: Variant[] | null}
interface Data {catalog: {name: string; description: string}; products: Product[]}
interface Choice {key: string; product: Product; variant?: Variant; price: number; stock: number; label: string}

/** Une ligne par article vendable (produit ou variante). */
const choices = (products: Product[]): Choice[] =>
  products.flatMap(p =>
    p.variants?.length
      ? p.variants.map(v => ({key: `${p.id}/${v.id}`, product: p, variant: v, price: v.price_minor || p.price_minor, stock: v.stock, label: `${p.title} · ${v.name}`}))
      : [{key: p.id, product: p, price: p.price_minor, stock: p.stock, label: p.title}],
  );

export default function CatalogPage() {
  const {id} = useParams<{id: string}>();
  const [data, setData] = useState<Data>();
  const [cart, setCart] = useState<Record<string, number>>({});
  const [phone, setPhone] = useState('+229');
  const [payment, setPayment] = useState<Payment>();
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const rails = useRails();

  const load = useCallback(() => {
    api<Data>(`/v1/public/catalogs/${encodeURIComponent(id)}`).then(setData, e => setError((e as Error).message));
  }, [id]);
  useEffect(load, [load]);

  const items = choices(data?.products ?? []);
  const selected = items.filter(c => cart[c.key]);
  // Affichage seulement : le total qui fait foi est recalculé par le serveur.
  const total = selected.reduce((sum, c) => sum + c.price * cart[c.key], 0);

  async function order(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError('');
    try {
      const out = await api<{payment: Payment}>('/v1/public/orders', {
        method: 'POST',
        body: {catalog_id: id, phone, rail: rails.rail, items: selected.map(c => ({product_id: c.product.id, variant_id: c.variant?.id ?? '', quantity: cart[c.key]}))},
      });
      setPayment(out.payment);
    } catch (err) {
      setError((err as Error).message);
      load(); // le stock a pu changer
    } finally {
      setBusy(false);
    }
  }

  if (payment) {
    return (
      <main className="page"><section className="card"><Brand /><PaymentStatus initial={payment} /></section></main>
    );
  }
  return (
    <main className="wide stack">
      <Brand />
      {data ? (
        <>
          <h1>{data.catalog.name}</h1>
          {data.catalog.description && <p className="muted">{data.catalog.description}</p>}
          <div className="shop">
            {items.map(c => {
              const quantity = cart[c.key] ?? 0;
              const set = (n: number) => setCart({...cart, [c.key]: Math.max(0, Math.min(n, c.stock))});
              return (
                <article key={c.key} className="card stack">
                  {c.product.images?.[0] && <a href={`/produit/${c.product.id}`}><img src={c.product.images[0]} alt={c.label} /></a>}
                  <h2><a href={`/produit/${c.product.id}`}>{c.label}</a></h2>
                  <p className="who">{money(c.price, c.product.currency)}</p>
                  {c.stock === 0 ? (
                    <p className="muted">Épuisé</p>
                  ) : quantity === 0 ? (
                    <button className="btn soft" onClick={() => set(1)}>Ajouter</button>
                  ) : (
                    <div className="row">
                      <button className="btn soft step" aria-label="Retirer un" onClick={() => set(quantity - 1)}>−</button>
                      <span className="who grow center">{quantity}</span>
                      <button className="btn soft step" aria-label="Ajouter un" onClick={() => set(quantity + 1)}>+</button>
                    </div>
                  )}
                </article>
              );
            })}
          </div>
          {selected.length > 0 && (
            <form className="card stack" onSubmit={order}>
              <h2>Total : {money(total, selected[0].product.currency)}</h2>
              <PhoneField value={phone} onChange={setPhone} />
              <Rails {...rails} />
              <button className="btn" disabled={busy || phone.length < 9}>{busy ? 'Envoi…' : 'Commander et payer'}</button>
            </form>
          )}
        </>
      ) : !error ? (
        <p className="muted">Chargement…</p>
      ) : null}
      {error && <p className="error">{error}</p>}
    </main>
  );
}
