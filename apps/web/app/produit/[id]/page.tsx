import type {Metadata} from 'next';
import {API_BASE, money} from '../../../lib/api';
import {Brand} from '../../../components/ui';
import {ProductData, ProductView} from './view';

type Props = {params: Promise<{id: string}>};

async function load(id: string): Promise<ProductData | null> {
  const res = await fetch(`${API_BASE}/v1/public/products/${encodeURIComponent(id)}`, {cache: 'no-store'}).catch(() => null);
  return res?.ok ? ((await res.json()) as ProductData) : null;
}

/** L'aperçu (image, nom, prix) affiché quand le lien est partagé. */
export async function generateMetadata({params}: Props): Promise<Metadata> {
  const data = await load((await params).id);
  if (!data) return {title: 'BullPay'};
  const {product, merchant_name} = data;
  const title = `${product.title} · ${money(product.price_minor, product.currency)}`;
  const description = product.description || `Commandez chez ${merchant_name} et payez par Mobile Money.`;
  const images = product.images?.slice(0, 1) ?? [];
  return {
    title,
    description,
    openGraph: {title, description, images, type: 'website', siteName: merchant_name},
    twitter: {card: images.length ? 'summary_large_image' : 'summary', title, description, images},
  };
}

export default async function ProductPage({params}: Props) {
  const data = await load((await params).id);
  if (!data) {
    return (
      <main className="page">
        <section className="card stack center">
          <Brand />
          <p className="who">Ce produit n’est pas disponible.</p>
          <p className="muted">Le vendeur l’a peut-être retiré. Sinon, réessayez dans un instant.</p>
        </section>
      </main>
    );
  }
  return <ProductView data={data} />;
}
