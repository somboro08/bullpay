import type {Metadata} from 'next';
import './globals.css';

export const metadata: Metadata = {
  title: 'Bullpay — Paiement instantané',
  description: 'Validez vos paiements instantanément depuis une notification sécurisée, sans quitter votre application.',
};

export default function RootLayout({children}: {children: React.ReactNode}) {
  return (
    <html lang="fr">
      <body>{children}</body>
    </html>
  );
}
