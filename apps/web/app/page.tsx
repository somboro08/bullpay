import Link from 'next/link';
import {Brand} from '../components/ui';

export default function HomePage() {
  return (
    <main className="page">
      <section className="card stack">
        <Brand />
        <h1>Faites-vous payer, validez en sécurité.</h1>
        <p className="muted">Demandes de paiement, liens à partager et catalogues. Chaque paiement est confirmé par le serveur.</p>
        <Link href="/dashboard" className="btn">Espace marchand</Link>
      </section>
    </main>
  );
}
