# dit-asrlib

Libreria Go per il riconoscimento vocale nelle applicazioni del DIT. Il motore si sceglie in fase di configurazione. Il codice che riceve l’audio e usa la trascrizione lavora con la stessa interfaccia `asr.Recognizer`.

| Pacchetto | Responsabilità |
| --- | --- |
| `asr` | Contratto comune per audio, risultati parziali e definitivi, capacità del motore e hotword |
| `kroko` | Modelli, runtime locale, protocollo e compilazione delle hotword |
| `voicecommands` | Sostituzioni sul testo riconosciuto, con il formato `voice-commands.json` già usato dalle applicazioni |

- [Riferimento dell'API Go](docs/api-go.md)
- [Implementazione Kroko](docs/implementazione-kroko.md)

## Riconoscimento in streaming

`kroko.Open` carica un modello locale e avvia il server su loopback. `Run` apre una sessione sul modello già caricato. Un nuovo `Run` apre una nuova sessione, per esempio dopo un cambio di microfono. L’applicazione fornisce campioni mono `float32` al sample rate indicato da `SampleRate()` e chiude il canale audio per ricevere gli ultimi risultati. Per mantenere il modello caricato tra due sessioni, passare a `Run` un contesto separato da quello di `Open`. Annullare il contesto di `Run` interrompe la sessione. `Close` libera il modello.

```go
import (
    "context"
    "fmt"

    asr "github.com/bilo1967/dit-asrlib"
    "github.com/bilo1967/dit-asrlib/kroko"
)

func transcribe(ctx context.Context, base string, audio16k <-chan []float32) error {
    penalty := -0.75
    engine, err := kroko.Open(ctx, kroko.Options{
        BaseDir:      base,
        HotWordBoost: 1.5,
        HotWords: []asr.HotWord{
            {Phrase: "Unione Ciechi"},
            {Phrase: "cechi", Bias: &penalty},
            {Phrase: "Cechi", Bias: &penalty},
        },
    })
    if err != nil {
        return err
    }
    defer engine.Close()
    return engine.Run(ctx, audio16k, func(result asr.Result) {
        if result.Final {
            fmt.Print(result.Text)
        }
    })
}
```

Copiare eseguibile e DLL sotto `kroko-pro/` e usare `kroko.ModelForID`, `model.Path(base)` e `kroko.DownloadModel` per preparare la cache. Il modello italiano Community 64-L è il predefinito. Per un modello Pro passare la chiave a `kroko.Options.Key`. I parametri avanzati di Kroko si leggono da `config/parameters.json`.

I risultati conservano gli spazi del motore. Con Kroko i segmenti definitivi possono cominciare con la punteggiatura della frase precedente o con l’ultima parte di una parola. Le applicazioni possono applicare `voicecommands.New(commands).Replace(testo)` dopo aver assemblato il testo, così un comando può attraversare il confine tra due segmenti. La sostituzione è indipendente dal decoder e dalle hotword.

L'esempio favorisce «Unione Ciechi» con il bias globale di `1.5` e penalizza le due grafie «cechi» e «Cechi» con un bias individuale di `-0.75`. Il valore individuale sostituisce quello globale. Kroko conserva le maiuscole e permette di scegliere la tokenizzazione dinamica o greedy. `engine.HotWordsStatus()` mostra le sequenze generate e quante il decoder ha caricato. Un futuro adattatore Moonshine potrà tradurre gli eventi di aggiornamento e completamento del suo trascrittore nell’interfaccia comune e dichiarare le capacità effettivamente supportate.

## Demo dal microfono

La [demo locale](cmd/kroko-demo/README.md) è disponibile come [pacchetto Windows x64 con GUI Wails](https://github.com/bilo1967/dit-asrlib/actions/workflows/kroko-demo-windows.yml) e consente di scegliere il microfono e il modello, vedere i risultati in streaming e modificare i file JSON di configurazione.

## Runtime Windows x64

| Prerelease | Uso |
| --- | --- |
| [Kroko 1.12.9 con hotword](https://github.com/bilo1967/dit-asrlib/releases/tag/kroko-pro-1.12.9-hotwords-724f9d99a9f6) | Runtime corrente, con esportazione del vocabolario e hotword |
| [Kroko 1.12.9 loopback](https://github.com/bilo1967/dit-asrlib/releases/tag/kroko-pro-runtime-1.12.9-windows-x64-loopback) | Runtime precedente, per le build che lo usano già |

Il workflow **Import verified Kroko release archives** pubblica le due copie dopo aver confrontato gli SHA-256 degli archivi e dei rispettivi file di checksum. **Build Kroko runtime only** ricompila la variante con hotword dai sorgenti upstream fissati e la verifica su Windows. **Build legacy Kroko runtime for Windows** conserva la procedura di compilazione della variante precedente. Modelli e chiavi si ottengono separatamente.

## Provenienza e test

Il backend Go e i test provengono da [LS.DIT, commit fb5cb92](https://github.com/bilo1967/LS.DIT/tree/fb5cb92311841ea9049ea054a6b8fcc8db0f6930/internal/kroko). La patch e la compilazione del runtime con hotword provengono da [DIT.tafono, commit 724f9d9](https://github.com/bilo1967/DIT.tafono/tree/724f9d99a9f6c7692371a4aa7de5b1d57f953598).

`go test ./...` esegue i test unitari e del protocollo indipendentemente dal runtime. Per i test sul decoder Windows, impostare `DIT_ASRLIB_KROKO_SMOKE` alla cartella contenente `kroko-pro/` ed eseguire `go test ./kroko -run '^TestCommunity' -v -timeout 10m`.
