import React, {useState} from 'react';
import {Alert, Image, ScrollView, Share, View} from 'react-native';
import {Add, Box1, Camera, Copy, ExportSquare, Link21, Share as ShareIcon, Shop, Warning2} from 'iconsax-react-native';
import {api, ApiError, Catalog, Page, PayLink, Product} from '../core/api';
import {money, toMinor} from '../core/format';
import {native} from '../core/native';
import {useLoad} from '../core/useLoad';
import {useNav} from '../nav/navigator';
import {Appear, Button, Card, Chips, ErrorText, Field, Header, Row, Screen, Segmented, Skeleton, State, Txt} from '../ui/kit';
import {space, usePalette} from '../ui/theme';

const share = (url: string, title: string) => Share.share({message: `${title}\n${url}`}).catch(() => {});

/** Envoi d'un formulaire avec blocage du double appui et affichage de l'erreur. */
function useSubmit() {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const run = async (job: () => Promise<void>) => {
    setBusy(true);
    setError('');
    try {
      await job();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return {busy, error, run};
}

function MerchantSetup({done}: {done: () => void}) {
  const [name, setName] = useState('');
  const {busy, error, run} = useSubmit();
  return (
    <Screen footer={<Button label="Créer mon espace" icon={Shop} busy={busy} disabled={!name.trim()}
      onPress={() => run(async () => { await api('/v1/merchants', 'POST', {name}); done(); })} />}>
      <State icon={Shop} title="Vendez avec BullPay" text="Donnez un nom à votre activité pour créer des liens de paiement et des catalogues." />
      <Field label="Nom de votre activité" value={name} onChangeText={setName} />
      <ErrorText message={error} />
    </Screen>
  );
}

const linkState = (l: PayLink) =>
  l.disabled ? 'Désactivé'
    : l.max_uses > 0 && l.uses >= l.max_uses ? 'Utilisé'
    : l.expires_at && new Date(l.expires_at) < new Date() ? 'Expiré' : 'Actif';

export function StudioTab({focused}: {focused: boolean}) {
  const nav = useNav();
  const [tab, setTab] = useState<'links' | 'catalogs'>('links');
  const merchant = useLoad(async () => {
    try {
      await api('/v1/merchants');
      return true;
    } catch (e) {
      if ((e as ApiError).code === 'merchant_required') return false;
      throw e;
    }
  });
  // Rafraîchit les listes au retour sur l'onglet et pendant qu'il est visible.
  const links = useLoad(() => (merchant.data ? api<Page<PayLink>>('/v1/links?limit=100') : Promise.resolve(undefined)), [merchant.data, focused], focused ? 6000 : 0);
  const catalogs = useLoad(() => (merchant.data ? api<Page<Catalog>>('/v1/catalogs?limit=100') : Promise.resolve(undefined)), [merchant.data, focused], focused ? 6000 : 0);

  if (merchant.data === false) {
    return <MerchantSetup done={merchant.reload} />;
  }
  const current = tab === 'links' ? links : catalogs;
  const error = merchant.error || current.error;
  return (
    <View style={{flex: 1}}>
      <Segmented value={tab} onChange={setTab} options={[{key: 'links', label: 'Paiements'}, {key: 'catalogs', label: 'Catalogues'}]} />
      <Screen padded={false} refreshing={current.busy} onRefresh={() => { merchant.reload(); current.reload(); }}
        footer={merchant.data ? <Button icon={Add} label={tab === 'links' ? 'Nouveau lien' : 'Nouveau catalogue'}
          onPress={() => nav.push(tab === 'links' ? 'newLink' : 'newCatalog')} /> : undefined}>
        {!current.data && !error ? <View style={{padding: space.md}}><Skeleton /></View> : null}
        {error ? <State icon={Warning2} tone="danger" title="Impossible de charger" text={error} action="Réessayer" onAction={() => { merchant.reload(); current.reload(); }} /> : null}
        {current.data?.items.length === 0 ? (
          <State icon={tab === 'links' ? Link21 : Box1} title={tab === 'links' ? 'Aucun lien' : 'Aucun catalogue'}
            text={tab === 'links' ? 'Créez un lien et partagez-le pour vous faire payer.' : 'Présentez vos produits et recevez des commandes.'} />
        ) : null}
        <View>
          {tab === 'links'
            ? links.data?.items.map((l, i) => (
              <Appear key={l.code} delay={Math.min(i, 8) * 40}>
                <Row icon={Link21} tone={linkState(l) === 'Actif' ? 'ok' : 'muted'} title={l.title}
                  detail={`${l.uses} paiement(s)`} value={money(l.amount_minor, l.currency)} note={linkState(l)}
                  onPress={() => nav.push('link', {code: l.code})} />
              </Appear>
            ))
            : catalogs.data?.items.map((k, i) => (
              <Appear key={k.id} delay={Math.min(i, 8) * 40}>
                <Row icon={Box1} tone={k.status === 'published' ? 'ok' : 'muted'} title={k.name} detail={k.description}
                  note={k.status === 'published' ? 'Publié' : k.status === 'archived' ? 'Archivé' : 'Brouillon'}
                  onPress={() => nav.push('catalog', {id: k.id})} />
              </Appear>
            ))}
        </View>
        {merchant.data ? <WebKey /> : null}
      </Screen>
    </View>
  );
}

export function NewLink() {
  const nav = useNav();
  const [title, setTitle] = useState('');
  const [amount, setAmount] = useState('');
  const [uses, setUses] = useState<'1' | '0'>('1');
  const [days, setDays] = useState<'1' | '7' | '30' | '0'>('7');
  const {busy, error, run} = useSubmit();
  const minor = toMinor(amount, 'XOF');
  const create = () => run(async () => {
    const link = await api<PayLink>('/v1/links', 'POST', {
      title, amount_minor: minor, currency: 'XOF', max_uses: Number(uses),
      ...(days === '0' ? {} : {expires_at: new Date(Date.now() + Number(days) * 864e5).toISOString()}),
    });
    nav.back();
    nav.push('link', {code: link.code});
  });
  return (
    <Screen header={<Header title="Nouveau lien" onBack={nav.back} />}
      footer={<Button label="Créer le lien" icon={Link21} busy={busy} disabled={!title.trim() || !minor} onPress={create} />}>
      <Field label="Motif du paiement" value={title} onChangeText={setTitle} autoFocus />
      <Field label="Montant en XOF" value={amount} onChangeText={setAmount} keyboardType="number-pad" style={{fontSize: 30}} />
      <Txt kind="small">Utilisation</Txt>
      <Chips value={uses} onChange={setUses} options={[{key: '1', label: 'Un seul paiement'}, {key: '0', label: 'Plusieurs paiements'}]} />
      <Txt kind="small">Valable</Txt>
      <Chips value={days} onChange={setDays} options={[{key: '1', label: '1 jour'}, {key: '7', label: '7 jours'}, {key: '30', label: '30 jours'}, {key: '0', label: 'Sans limite'}]} />
      <ErrorText message={error} />
    </Screen>
  );
}

function ShareCard({url, title}: {url: string; title: string}) {
  const c = usePalette();
  const [copied, setCopied] = useState(false);
  return (
    <Card>
      <Txt kind="small" color={c.soft}>{url}</Txt>
      <Button label="Partager" icon={ShareIcon} onPress={() => share(url, title)} />
      <Button label={copied ? 'Copié' : 'Copier le lien'} icon={Copy} tone="soft" onPress={() => native.copy(url).then(() => setCopied(true))} />
    </Card>
  );
}

export function LinkDetail({code}: {code: string}) {
  const nav = useNav();
  const {data, error, reload} = useLoad(async () => (await api<Page<PayLink>>('/v1/links?limit=100')).items.find(l => l.code === code), [code], 5000);
  const submit = useSubmit();
  const disable = () => Alert.alert('Désactiver ce lien ?', 'Plus personne ne pourra payer avec. Cette action est définitive.', [
    {text: 'Annuler', style: 'cancel'},
    {text: 'Désactiver', style: 'destructive', onPress: () => submit.run(async () => { await api(`/v1/links/${code}/disable`, 'POST', {}); await reload(); })},
  ]);
  return (
    <Screen header={<Header title="Lien de paiement" onBack={nav.back} />}>
      {!data && !error ? <Skeleton /> : null}
      <ErrorText message={error || submit.error} />
      {data ? (
        <Appear style={{gap: space.md}}>
          <Card style={{alignItems: 'center'}}>
            <Txt kind="heading" center>{data.title}</Txt>
            <Txt kind="display" center>{money(data.amount_minor, data.currency)}</Txt>
            <Txt kind="label">{linkState(data)} · {data.uses} paiement(s)</Txt>
          </Card>
          {linkState(data) === 'Actif' ? (
            <>
              <ShareCard url={data.url} title={data.title} />
              <Button label="Désactiver le lien" tone="danger" busy={submit.busy} onPress={disable} />
            </>
          ) : null}
        </Appear>
      ) : null}
    </Screen>
  );
}

export function NewCatalog() {
  const nav = useNav();
  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const {busy, error, run} = useSubmit();
  const create = () => run(async () => {
    const k = await api<Catalog>('/v1/catalogs', 'POST', {name, description});
    nav.back();
    nav.push('catalog', {id: k.id});
  });
  return (
    <Screen header={<Header title="Nouveau catalogue" onBack={nav.back} />}
      footer={<Button label="Créer le catalogue" icon={Box1} busy={busy} disabled={!name.trim()} onPress={create} />}>
      <Field label="Nom" value={name} onChangeText={setName} autoFocus />
      <Field label="Description (facultatif)" value={description} onChangeText={setDescription} />
      <ErrorText message={error} />
    </Screen>
  );
}

export function CatalogDetail({id}: {id: string}) {
  const nav = useNav();
  const {data, error, busy, reload} = useLoad(() => api<{catalog: Catalog; products: Product[]}>(`/v1/catalogs/${id}`), [id], 5000);
  const submit = useSubmit();
  const k = data?.catalog;
  const setStatus = (status: Catalog['status']) => submit.run(async () => { await api(`/v1/catalogs/${id}`, 'PUT', {status}); await reload(); });
  return (
    <Screen padded={false} header={<Header title={k?.name ?? 'Catalogue'} onBack={nav.back} />} refreshing={busy} onRefresh={reload}
      footer={k ? <Button label="Ajouter un produit" icon={Add} onPress={() => nav.push('newProduct', {catalog: id})} /> : undefined}>
      {!data && !error ? <View style={{padding: space.md}}><Skeleton /></View> : null}
      <View style={{paddingHorizontal: space.md}}><ErrorText message={error || submit.error} /></View>
      <View>
        {data?.products.map(p => (
          <Row key={p.id} onPress={() => nav.push('product', {catalog: id, id: p.id})} icon={Box1} tone={p.stock > 0 || p.variants?.length ? 'ok' : 'warn'} title={p.title}
            detail={p.variants?.length ? `${p.variants.length} variante(s)` : `Stock : ${p.stock}`}
            value={money(p.price_minor, p.currency)} />
        ))}
      </View>
      {data?.products.length === 0 ? <State icon={Box1} title="Aucun produit" text="Ajoutez un produit avant de publier." /> : null}
      {k ? (
        <View style={{padding: space.md, gap: space.md}}>
          {k.status === 'published' ? (
            <>
              <ShareCard url={k.url} title={k.name} />
              <Button label="Retirer de la vente" tone="soft" busy={submit.busy} onPress={() => setStatus('draft')} />
            </>
          ) : (
            <Button label="Publier le catalogue" icon={ExportSquare} busy={submit.busy} disabled={!data?.products.length} onPress={() => setStatus('published')} />
          )}
        </View>
      ) : null}
    </Screen>
  );
}

/** La clé n'est montrée qu'une fois : en créer une nouvelle annule l'ancienne. */
function WebKey() {
  const [key, setKey] = useState('');
  const [copied, setCopied] = useState(false);
  const {busy, error, run} = useSubmit();
  const create = () => run(async () => {
    const id = (await api<{items: {id: string}[]}>('/v1/merchants')).items[0].id;
    setKey((await api<{api_key: string}>(`/v1/merchants/${id}/rotate-key`, 'POST', {})).api_key);
    setCopied(false);
  });
  const ask = () => Alert.alert('Créer une clé ?', 'Une clé précédente cessera de fonctionner. Ne la partagez avec personne.', [
    {text: 'Annuler', style: 'cancel'},
    {text: 'Créer', onPress: create},
  ]);
  return (
    <View style={{padding: space.md, gap: space.sm}}>
      {key ? (
        <Card>
          <Txt kind="small">{key}</Txt>
          <Button label={copied ? 'Copiée' : 'Copier la clé'} icon={Copy} onPress={() => native.copy(key).then(() => setCopied(true))} />
        </Card>
      ) : null}
      <Button label="Clé pour le site web" tone="plain" busy={busy} onPress={ask} />
      <ErrorText message={error} />
    </View>
  );
}

/** Choix d'une photo puis envoi ; renvoie son adresse publique. */
async function uploadPhoto(): Promise<string> {
  const data_base64 = await native.pickImage();
  return data_base64 ? (await api<{url: string}>('/v1/media', 'POST', {data_base64})).url : '';
}

function Photos({images, onAdd, busy}: {images: string[]; onAdd: () => void; busy: boolean}) {
  return (
    <View style={{gap: space.sm}}>
      {images.length ? (
        <ScrollView horizontal contentContainerStyle={{gap: space.sm}}>
          {images.map(uri => <Image key={uri} source={{uri}} style={{width: 140, height: 140, borderRadius: 16}} />)}
        </ScrollView>
      ) : null}
      {images.length < 8 ? <Button label="Ajouter une photo" icon={Camera} tone="soft" busy={busy} onPress={onAdd} /> : null}
    </View>
  );
}

export function NewProduct({catalog}: {catalog: string}) {
  const nav = useNav();
  const [title, setTitle] = useState('');
  const [description, setDescription] = useState('');
  const [images, setImages] = useState<string[]>([]);
  const [price, setPrice] = useState('');
  const [stock, setStock] = useState('1');
  const [mode, setMode] = useState<'unit' | 'lot' | 'weight'>('unit');
  const {busy, error, run} = useSubmit();
  const minor = toMinor(price, 'XOF');
  const addPhoto = () => run(async () => {
    const url = await uploadPhoto();
    if (url) setImages(all => [...all, url]);
  });
  const create = () => run(async () => {
    await api(`/v1/catalogs/${catalog}/products`, 'POST', {title, description, images, price_minor: minor, currency: 'XOF', stock: Number(stock) || 0, sale_mode: mode});
    nav.back();
  });
  return (
    <Screen header={<Header title="Nouveau produit" onBack={nav.back} />}
      footer={<Button label="Ajouter" icon={Add} busy={busy} disabled={!title.trim() || !minor} onPress={create} />}>
      <Photos images={images} onAdd={addPhoto} busy={busy} />
      <Field label="Nom du produit" value={title} onChangeText={setTitle} />
      <Field label="Détails (taille, matière, livraison…)" value={description} onChangeText={setDescription} multiline />
      <Field label="Prix en XOF" value={price} onChangeText={setPrice} keyboardType="number-pad" />
      <Field label="Quantité en stock" value={stock} onChangeText={t => setStock(t.replace(/\D/g, ''))} keyboardType="number-pad" />
      <Txt kind="small">Vente</Txt>
      <Chips value={mode} onChange={setMode} options={[{key: 'unit', label: 'À l’unité'}, {key: 'lot', label: 'Par lot'}, {key: 'weight', label: 'Au poids'}]} />
      <ErrorText message={error} />
    </Screen>
  );
}

export function ProductDetail({catalog, id}: {catalog: string; id: string}) {
  const nav = useNav();
  const c = usePalette();
  const {data, error, reload} = useLoad(() => api<{catalog: Catalog; products: Product[]}>(`/v1/catalogs/${catalog}`), [catalog]);
  const submit = useSubmit();
  const p = data?.products.find(x => x.id === id);
  const addPhoto = () => submit.run(async () => {
    const url = await uploadPhoto();
    if (url && p) {
      await api(`/v1/catalogs/${catalog}/products/${id}`, 'PUT', {images: [...(p.images ?? []), url]});
      await reload();
    }
  });
  return (
    <Screen header={<Header title="Produit" onBack={nav.back} />}>
      {!data && !error ? <Skeleton /> : null}
      <ErrorText message={error || submit.error} />
      {p ? (
        <Appear style={{gap: space.md}}>
          <Photos images={p.images ?? []} onAdd={addPhoto} busy={submit.busy} />
          <Txt kind="title">{p.title}</Txt>
          <Txt kind="display">{money(p.price_minor, p.currency)}</Txt>
          {p.description ? <Txt color={c.soft}>{p.description}</Txt> : null}
          {data?.catalog.status === 'published'
            ? <ShareCard url={p.url} title={`${p.title} · ${money(p.price_minor, p.currency)}`} />
            : <Txt color={c.soft}>Publiez le catalogue pour partager ce produit.</Txt>}
        </Appear>
      ) : null}
    </Screen>
  );
}
