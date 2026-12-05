# Implementazione Kroko

L'adattatore Go mantiene un processo Kroko con il modello caricato e apre un WebSocket locale per ogni sessione. Il contratto comune del pacchetto `asr` resta limitato a campioni PCM, risultati e capacità del decoder. L'avvio del processo, la configurazione del decoder e la traduzione del protocollo sono responsabilità di `kroko`.

## Dal modello alla sessione

1. [`recognizer.go`](../kroko/recognizer.go) risolve la directory base e il modello, applica i default e converte la lista di `asr.HotWord` nella configurazione interna `HotWords`.
2. [`process.go`](../kroko/process.go) verifica configurazione ed eseguibile, legge le opzioni esposte da `--help` e prepara il vocabolario e l'eventuale file di hotword. Il probe di `--help` ha un limite di 5 secondi. `Capabilities()` espone entrambe le funzioni hotword quando il runtime dichiara `--export-tokens` e `--hotwords-report-file`.
3. Il processo figlio parte dalla directory `kroko-pro/`. Go sceglie una porta tramite un bind temporaneo a `127.0.0.1:0`, la passa al figlio e sonda il WebSocket fino al primo handshake riuscito, con un limite di 90 secondi per questa fase. La patch del runtime vincola l'ascolto a loopback. Su Windows il processo parte a console nascosta.
4. Dopo l'handshake, l'adattatore legge l'eventuale report delle hotword. `Open` chiude il processo e restituisce un errore in caso di capacità mancante, errore generale delle hotword o errore di una singola voce. `StartProcess` può restituire un processo pronto con uno stato di errore o con alcune voci scartate, così il trasporto desktop può esporre la diagnostica.
5. `Recognizer.Run` apre una nuova connessione al server già residente. Un mutex impedisce due `Run` concorrenti sulla stessa istanza. La fine della sessione chiude il socket. `Close` o la cancellazione del contesto di apertura terminano il figlio, che viene atteso da Go.

### Protocollo audio e risultati

| Direzione | Dato | Interpretazione |
| --- | --- | --- |
| Go → Kroko | Frame binario | PCM mono `float32` little-endian a 16 kHz. Un chunk Go non vuoto produce un frame. |
| Go → Kroko | Testo `Done` | Richiesta di flush dopo la chiusura del canale audio. |
| Kroko → Go | JSON con `text`, `type`, `is_final` | È definitivo se `type == "final"` o `is_final == true`. Il parser salta i messaggi JSON non interpretabili e i definitivi vuoti. |
| Kroko → Go | Testo `Done!` | Fine della sessione dopo il flush. |

L'adattatore passa `text` al chiamante così come lo riceve. Spazi iniziali, punteggiatura differita e parole divise contano per l'assemblaggio del testo. Le scritture hanno un limite di 5 secondi e l'attesa del flush è di 6 secondi dopo l'invio di `Done`. Un `Done!` prematuro produce un errore. La cancellazione della sessione chiude il socket per sbloccare anche il lettore.

[`stream.go`](../kroko/stream.go) riusa lo stesso parser per il trasporto desktop. Converte PCM16 in `float32` dividendo ogni campione con segno per `32768`. Traduce i risultati nei pacchetti `interim` e `final` e il marker desktop `{1}` nella richiesta nativa `Done`.

## Archivio e cache del vocabolario

[`models.go`](../kroko/models.go) risolve il modello da un catalogo e scarica l'archivio in un file temporaneo accanto alla destinazione. Il download controlla HTTP 200, completezza, limite di 512 MiB, intestazione di licenza e SHA-256 atteso per Community. Per i modelli Pro del catalogo calcola lo SHA-256 del download. Dopo la pubblicazione dell'archivio registra dimensione e hash in `<modello>.data.verified`.

[`vocabulary.go`](../kroko/vocabulary.go) carica la tabella durante l'avvio, anche con una lista di hotword vuota.

- **Community.** Go legge l'archivio `.data`, salta intestazione ed encoder, decoder e joiner, poi legge il blocco dei token.
- **Pro.** Go lancia l'eseguibile con `--model`, `--key`, `--print-args=false` e `--export-tokens`. Il runtime usa il normale caricatore con licenza, scrive la tabella in un file temporaneo e termina. Go impone un limite di 90 secondi all'esportazione.

Ogni riga della tabella contiene un simbolo e un ID numerico. Il parser verifica UTF-8, gli ID non negativi e l'unicità di simboli e ID. Dopo l'estrazione Go calcola lo SHA-256 dell'archivio e verifica che il file sia rimasto lo stesso durante l'operazione. Per Community confronta anche l'hash con quello di catalogo. Scrive `<modello>.data.vocabulary.json` accanto all'archivio, con dimensione, mtime, hash e tabella. Alla riapertura, la cache viene riusata dopo i controlli sui metadati e sulla tabella. Per Community viene confrontato anche l'hash registrato con quello di catalogo.

Gli errori del vocabolario compaiono in `VocabularyWarning`. Se la sola scrittura della cache fallisce, la tabella estratta resta disponibile per l'avvio corrente. Un vocabolario mancante blocca l'applicazione delle voci con bias diverso da zero.

## Compilazione delle hotword

[`hotwords.go`](../kroko/hotwords.go) normalizza la frase in NFC e compatta gli spazi, conservando il case. Se il vocabolario usa `▁`, la inserisce all'inizio e tra le parole. Altrimenti concatena le parole per la ricerca dei token. Entrambi i metodi saltano i simboli che iniziano con `<` o `:`.

| Metodo | Implementazione |
| --- | --- |
| `dynamic` | Scorre gli offset da destra verso sinistra, sui confini UTF-8. Conserva fino a tre percorsi per posizione, ordinati per numero di token crescente, somma degli ID crescente e infine ordine lessicografico della sequenza. È il default. |
| `greedy` | Scorre da sinistra e prende il token più lungo tra i prefissi disponibili. Produce una sequenza se arriva alla fine. In caso di vicolo cieco ritenta con il metodo dinamico e registra `dynamic-fallback` per quella voce. |

Il modello fornisce la tabella simboli/ID. Le segmentazioni sono quindi euristiche basate sul vocabolario. Una frase che il modello non riesce a rappresentare compare con un errore nella sua voce di diagnostica.

Per ogni sequenza valida Go scrive una riga di token separati da spazi in `hotwords.txt`. Con un peso individuale diverso da zero aggiunge il suffisso ` :valore`, che sostituisce il peso globale. Kroko interpreta `:0` come eredità del globale, quindi l'adattatore omette le frasi impostate esplicitamente a zero. Il file generato e il report risiedono in una sottodirectory temporanea accanto al modello, rimossa quando il processo termina.

Il server riceve questi argomenti per le hotword attive.

```text
--decoding-method=modified_beam_search
--modeling-unit=tokens
--hotwords-file=<percorso>/hotwords.txt
--hotwords-score=1.5
--hotwords-report-file=<percorso>/report.json
```

[La patch C++](../scripts/kroko-hotwords.patch) aggiunge il passaggio diretto dei token, l'esportazione del vocabolario e il report JSON. In modalità `tokens`, se il decoder segnala un errore di conversione, la patch svuota sequenze e pesi prima di costruire il grafo di contesto. Go considera confermato il caricamento quando il report ha `encoded: true` e `loaded` corrisponde al numero di righe generate. Il conteggio verifica il caricamento delle sequenze. L'effetto sul riconoscimento si valuta con audio di prova.

## Parametri del runtime

A ogni avvio del processo, [`parameters.go`](../kroko/parameters.go) legge l'eventuale `config/parameters.json` sotto la directory base e applica gli override ai default.

```json
{
  "--max-batch-size": 1,
  "--warm-up": 5,
  "--num-threads": 4
}
```

Le chiavi accettano la grafia canonica `--nome-opzione`. I valori possono essere stringhe, numeri o booleani. Vengono passati come singoli argomenti `--nome=valore` senza shell. `--max-batch-size` e `--num-threads` accettano interi positivi. `--warm-up` accetta interi da 0 a 99. Gli eventuali valori espliciti in `Options.Runtime` prevalgono sulle rispettive voci del file. Gli argomenti che controllano modello, licenza, endpoint, frequenza, hotword, export e configurazione del collegamento sono riservati alla libreria. Un file presente e non valido interrompe l'avvio. Il file viene riletto quando si riapre il modello, così le sessioni che riusano lo stesso processo condividono la configurazione di avvio.

## Build e verifiche

Il [README](../README.md#runtime-windows-x64) indica le prerelease Windows x64. Il workflow [di build del runtime](../.github/workflows/kroko-runtime.yml) e [lo script di preparazione](../scripts/prepare-kroko-runtime.py) gestiscono i sorgenti fissati e la patch. I test Go coprono validazione, cache, tokenizzazione e protocollo. Il [test del runtime reale](../kroko/runtime_test.go) esercita due sessioni sullo stesso modello Community e verifica il report di caricamento con bias ereditato, positivo, negativo e zero. Per abilitarlo, impostare `DIT_ASRLIB_KROKO_SMOKE` alla directory base contenente `kroko-pro/`.

```sh
go test ./...
go test ./kroko -run '^TestCommunity' -v -timeout 10m
```

[Riferimento dell'API Go](api-go.md)
