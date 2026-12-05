# Demo Kroko dal microfono

## Pacchetto Windows x64

1. Apri l'ultima esecuzione riuscita del [workflow della demo](https://github.com/bilo1967/dit-asrlib/actions/workflows/kroko-demo-windows.yml) e scarica **Kroko-Demo-Windows-x64** dalla sezione **Artifacts**.
2. Estrai tutto lo ZIP in una cartella scrivibile e avvia `Kroko-Demo.exe`. Si apre una finestra Wails. Il pacchetto include il runtime Kroko. Se Windows richiede WebView2, installa il [runtime Evergreen](https://developer.microsoft.com/microsoft-edge/webview2/#download).
3. Usa **Rileva** per vedere i microfoni disponibili, seleziona il modello e premi l'icona del microfono. L'anello pulsa durante la registrazione. La demo scarica il modello al primo uso.
4. Premi di nuovo il microfono per chiudere l'audio e ricevere l'ultimo risultato.

La demo salva i modelli e la configurazione accanto all'eseguibile. Se la porta locale 8765 è già occupata, chiudi l'altra istanza o specifica una porta diversa con `-port`.

## File JSON

Al primo avvio, la demo copia i [quattro esempi](https://github.com/bilo1967/dit-asrlib/tree/main/cmd/kroko-demo/config) in `demo-config/`. **Configurazione JSON** apre i file, li rende modificabili e valida la struttura al salvataggio. Le modifiche vengono lette all'avvio della trascrizione successiva.

| File | Contenuto |
| --- | --- |
| `preferences.json` | ID del microfono e ID del modello. Le due selezioni aggiornano il file. Un microfono vuoto usa il dispositivo di sistema. |
| `parameters.json` | Chiave Pro in `apiKey`, soglie dell'endpointing in secondi e parametri del runtime `maxBatchSize` (1), `warmUp` (5) e `numThreads` (4). Il campo della chiave è vuoto nell'esempio. La chiave inserita viene conservata in chiaro nella configurazione locale. |
| `hotwords.json` | Una frase per riga in `text`, bias globale, metodo di tokenizzazione e bias per grafia. Il campo `language` limita la lista alla lingua del modello. L'esempio italiano usa `"Italian"`. |
| `voice-commands.json` | Dizionario dei comandi vocali in formato `t` e `r`. La demo applica le sostituzioni a ciascun frammento. |

Kroko legge gli eventuali override CLI dal consueto `config/parameters.json` sotto la directory base. I valori di batch, warm-up e thread presenti in `demo-config/parameters.json` prevalgono sulle corrispondenti impostazioni CLI. I file della demo già esistenti vengono conservati. I campi mancanti ereditano gli override CLI o i valori predefiniti.

## Risultati

Il parziale viene aggiornato su una sola riga. Una volta definitivo, il frammento resta nella lista con una durata indicativa. Il pannello mantiene la sua altezza e scorre automaticamente verso l'ultimo risultato. Il tempo è misurato dall'arrivo del primo audio o del definitivo precedente e include eventuali pause e latenza di elaborazione. Per la prossima sessione la demo riusa il modello caricato quando la configurazione del decoder coincide, anche se cambia il microfono.

La pagina e il WebSocket sono disponibili su loopback. La finestra Wails invia il PCM al processo Go locale, che lo passa a Kroko. Il download del modello e l'eventuale attivazione Pro usano la rete.

## Dal sorgente

La variante browser si avvia con `go run ./cmd/kroko-demo` e si apre su [http://127.0.0.1:8765](http://127.0.0.1:8765). Per la finestra Wails su Windows, la build usa il modulo alternativo `go.desktop.mod`, per mantenere Wails fuori dalle dipendenze della libreria.

```powershell
go build -modfile=go.desktop.mod -mod=mod '-tags=desktop,production' '-ldflags=-H windowsgui' -o Kroko-Demo.exe ./cmd/kroko-demo
```

Per eseguirla dal sorgente, estrai il [runtime Kroko con hotword](https://github.com/bilo1967/dit-asrlib/releases/tag/kroko-pro-1.12.9-hotwords-724f9d99a9f6) in `kroko-pro/`, accanto all'eseguibile. Il flag `-base` indica una diversa directory per runtime, modelli e configurazione.

[TODO](https://github.com/bilo1967/dit-asrlib/blob/main/cmd/kroko-demo/todo.txt) · [API Go](https://github.com/bilo1967/dit-asrlib/blob/main/docs/api-go.md)
