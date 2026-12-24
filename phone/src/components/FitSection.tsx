// Fit (More > Analytics): which provider and model passes which kind of task, from GET /v1/fit.
// One row per provider, model and kind: pass rate, n, median cost and median minutes. A row
// under min_samples shows no rate and is greyed; n is on every row. No ranking words.
import { useEffect, useState } from 'react';
import { Text, View } from 'react-native';
import { errorText } from '../lib/hub';
import { fitKinds, fitRows, providerName, type FitDoc } from '../lib/format/providers';
import { useHubApi } from './hub-api';
import { useTheme } from './theme';
import { Card, Chip, Muted, Section } from './ui';

export default function FitSection() {
  const api = useHubApi();
  const t = useTheme();
  const client = api.client;
  const [doc, setDoc] = useState<FitDoc | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [kind, setKind] = useState('');

  useEffect(() => {
    if (!client) return;
    let live = true;
    client.fit({ window: '30d' }).then(
      (d) => {
        if (!live) return;
        setDoc(d);
        setError(null);
      },
      (e: unknown) => {
        if (live) setError(errorText(e, 'Could not load fit'));
      },
    );
    return () => {
      live = false;
    };
  }, [client]);

  const kinds = fitKinds(doc);
  const rows = fitRows(doc, kind);
  return (
    <Section title="Fit, last 30 days">
      {error ? <Muted>{error}</Muted> : null}
      {kinds.length ? (
        <View testID="fit-kinds" style={{ flexDirection: 'row', flexWrap: 'wrap' }}>
          <Chip testID="fit-kind-all" label="All kinds" on={kind === ''} onPress={() => setKind('')} />
          {kinds.map((k) => (
            <Chip key={k} testID={`fit-kind-${k}`} label={k} on={kind === k} onPress={() => setKind(k)} />
          ))}
        </View>
      ) : null}
      {rows.length ? (
        <Card style={{ gap: 10 }}>
          {rows.map((r) => (
            <View key={`${r.provider}-${r.model}-${r.task_kind}`} testID="fit-row" style={{ gap: 2, opacity: r.greyed ? 0.55 : 1 }}>
              <View style={{ flexDirection: 'row', justifyContent: 'space-between', gap: 12 }}>
                <Text style={{ color: t.text, fontWeight: '600', flexShrink: 1 }}>{`${providerName(r.provider)} ${r.model}`}</Text>
                <Text testID="fit-rate" style={{ color: t.text }}>{r.rate}</Text>
              </View>
              <Muted>{`${r.task_kind} · n=${r.n} · ${r.cost} median cost · ${r.minutes} median minutes`}</Muted>
            </View>
          ))}
        </Card>
      ) : (
        <Muted>{doc ? 'No finished jobs in this window.' : error ? '' : 'Loading…'}</Muted>
      )}
      <Muted>{`A pass rate shows once a row has ${doc?.min_samples ?? 5} jobs. Fewer, and only n is shown.`}</Muted>
    </Section>
  );
}
