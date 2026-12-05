# Demo Kroko dal microfono

La demo usa il runtime Kroko per Windows x64 e acquisisce l'audio nel browser. Chrome ed Edge sono i browser di riferimento.

1. Estrai l'[archivio del runtime con hotword](https://github.com/bilo1967/dit-asrlib/releases/tag/kroko-pro-1.12.9-hotwords-724f9d99a9f6) in una cartella `kroko-pro` nella radice del repository. L'eseguibile e le DLL devono trovarsi direttamente in quella cartella.
2. Dalla radice del repository, con Go 1.26 o successivo, esegui `go run ./cmd/kroko-demo`.
3. Apri [http://127.0.0.1:8765](http://127.0.0.1:8765). Usa **Rileva** per autorizzare il browser e visualizzare i microfoni con i loro nomi. Seleziona un modello e premi **Avvia trascrizione**. La demo scarica il modello al primo uso.
4. Premi **Ferma trascrizione** per chiudere l'audio e ricevere l'ultimo risultato.

Puoi anche generare l'eseguibile Windows con `go build -o kroko-demo.exe ./cmd/kroko-demo` e avviarlo dalla directory che contiene `kroko-pro`. Il flag `-base` indica una diversa directory per runtime, modelli e configurazione. Il flag `-port` cambia la porta HTTP. Per terminare il server premi Ctrl+C nel terminale.

## File JSON

Al primo avvio, la demo copia i [quattro esempi](config/) in `demo-config/` sotto la directory base. **Configurazione JSON** apre i file, li rende modificabili e valida la struttura al salvataggio. Le modifiche vengono lette all'avvio della trascrizione successiva.

| File | Contenuto |
| --- | --- |
| `preferences.json` | ID del microfono del browser e ID del modello. Le due selezioni nella pagina aggiornano il file. Un microfono vuoto usa il dispositivo di sistema. |
| `parameters.json` | Chiave Pro in `apiKey` e soglie dell'endpointing in secondi. Il campo della chiave è vuoto nell'esempio. La chiave inserita viene conservata in chiaro nella configurazione locale. |
| `hotwords.json` | Una frase per riga in `text`, bias globale, metodo di tokenizzazione e bias per grafia. Il campo `language` limita la lista alla lingua del modello. L'esempio italiano usa `"Italian"`. |
| `voice-commands.json` | Dizionario dei comandi vocali in formato `t` e `r`. La demo applica le sostituzioni a ciascun frammento. |

Kroko legge gli eventuali override CLI dal consueto `config/parameters.json` sotto la directory base. La configurazione della demo si trova in `demo-config/parameters.json`.

## Risultati

Il parziale viene aggiornato su una sola riga. Una volta definitivo, il frammento resta nella lista con una durata indicativa. Il tempo è misurato dall'arrivo del primo audio o del definitivo precedente e include eventuali pause e latenza di elaborazione. Per la prossima sessione la demo riusa il modello caricato quando la configurazione del decoder coincide, anche se cambia il microfono.

La pagina e il WebSocket sono disponibili su loopback. Il browser invia il PCM al processo Go locale, che lo passa a Kroko. Il download del modello e l'eventuale attivazione Pro usano la rete.

[TODO](todo.txt) · [API Go](../../docs/api-go.md)
