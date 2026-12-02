# Ceca Player (Android)

Natywny odtwarzacz muzyki na Androida napisany w Kotlinie i Jetpack Compose z **Material 3 Expressive**, oparty w 100% na bazie **`ceca.db`** (zero Android MediaStore, zero uprawnień sieciowych).

## Funkcje
- **100% `ceca.db`** — bezpośredni odczyt bazy SQLite (`artists`, `albums`, `tracks`), okładek `cover.jpg`, plików `.opus` oraz zsynchronizowanych tekstów `.yaml` (obsługa dostępu bezpośredniego do pamięci z automatycznym wykrywaniem `/Music/ceca.db` oraz trybu SAF; kopia migawkowa bazy w cache nie blokuje Syncthing).
- **Minimalizm skoncentrowany na albumach** — brak dolnego paska nawigacji, playlist czy zbędnych zakładek; główny widok to czytelna lista albumów w wierszach z sortowaniem i wyszukiwarką albumów oraz utworów (niewrażliwą na polskie znaki diakrytyczne i wielkość liter).
- **Material 3 Expressive & Morphing** — `MaterialExpressiveTheme` + `MotionScheme.expressive()`, shared-element transitions (wiersz albumu ↔ widok albumu, wyszukiwarka, floating Mini Player ↔ Now Playing), shape-morphing przycisku Play/Pause (`androidx.graphics.shapes.Morph`), falujący pasek postępu (`WavySeekBar`), delikatne dynamiczne barwienie z okładki albumu oraz natywne **Predictive Back** na każdym ekranie.
- **Synced Lyrics** — płynna synchronizacja z plikami `.yaml` z biblioteki Ceca (w tym legacy sufiks `s` i przerwy instrumentalne), podgląd aktualnego wersu pod okładką oraz kliknięcie w dowolny wers, aby natychmiast przewinąć utwór.
- **Aktywne wyjście Bluetooth** — na żywo pokazuje podłączone słuchawki Bluetooth (np. nazwę modelu z `MediaRouter2` / `AudioManager`), a kliknięcie otwiera natywny systemowy przełącznik wyjścia audio Androida.
- **Media3 ExoPlayer** — płynne odtwarzanie `.opus` bez przerw (gapless), automatyczna pauza przy odłączeniu słuchawek, obsługa ekranu blokady, powiadomień i przycisków na słuchawkach.

## Budowanie

```bash
cd android
./gradlew assembleDebug
```

Na NixOS (gdy domyślny `aapt2` z Maven nie jest spatchowany pod NixOS):

```bash
./gradlew assembleDebug \
  -Pandroid.aapt2FromMavenOverride="$ANDROID_HOME/build-tools/36.0.0/aapt2"
```
