import {ArrowRight, ShieldTick, Wallet3} from 'iconsax-react';
import Link from 'next/link';

export default function HomePage() {
  return (
    <main className="bp-page">
      <section className="bp-card" style={{textAlign: 'center'}}>
        <div style={{display: 'flex', justifyContent: 'center', marginBottom: 16}}>
          <span className="bp-badge" style={{width: 60, height: 60}}>
            <Wallet3 size={30} color="#FFC107" variant="Bold" />
          </span>
        </div>
        <h1 className="bp-dash-title" style={{marginTop: 0}}>Bullpay</h1>
        <p className="bp-desc" style={{fontSize: 13.5, marginTop: 8, marginBottom: 22}}>
          Paiement instantané par notification heads-up, confirmation à 2 chiffres et grand livre en partie double.
        </p>
        <Link href="/dashboard" className="bp-btn-primary">
          Ouvrir le dashboard marchand
          <ArrowRight size={17} color="#0D0D0D" variant="Bold" />
        </Link>
        <p className="bp-hint" style={{display: 'flex', alignItems: 'center', justifyContent: 'center', gap: 6}}>
          <ShieldTick size={15} color="#FFC107" variant="Bold" />
          API Go + PostgreSQL + Redis
        </p>
      </section>
    </main>
  );
}
