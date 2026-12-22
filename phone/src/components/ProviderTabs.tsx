// One tab per provider that has an account (Claude, Grok, Antigravity): Accounts shows one
// provider's seats at a time. Claude is always listed, even with no seats.
import { Pressable, Text, View } from 'react-native';
import type { ProviderTab } from '../lib/format/providers';
import { useTheme } from './theme';

export default function ProviderTabs({ tabs, active, onSelect }: { tabs: ProviderTab[]; active: string; onSelect: (id: string) => void }) {
  const t = useTheme();
  if (tabs.length < 2) return null;
  return (
    <View accessibilityRole="tablist" style={{ flexDirection: 'row', gap: 6, flexWrap: 'wrap' }}>
      {tabs.map((p) => {
        const on = p.id === active;
        return (
          <Pressable
            key={p.id}
            accessibilityRole="tab"
            accessibilityState={{ selected: on }}
            accessibilityLabel={`${p.name}, ${p.count} ${p.count === 1 ? 'account' : 'accounts'}`}
            testID={`provider-tab-${p.id}`}
            onPress={() => onSelect(p.id)}
            style={{ paddingVertical: 7, paddingHorizontal: 12, borderBottomWidth: 2, borderBottomColor: on ? t.accent : 'transparent' }}
          >
            <Text style={{ color: on ? t.text : t.muted, fontWeight: on ? '700' : '500', fontSize: 14 }}>{`${p.name} ${p.count}`}</Text>
          </Pressable>
        );
      })}
    </View>
  );
}
