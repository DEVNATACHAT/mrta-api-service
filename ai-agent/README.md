# MRTA AI backend handoff

This folder contains a mock-only AI API that an existing frontend can call. It includes a prebuilt SQLite database and five non-secret mock policy documents. It does not require the standalone `chat.html` page to run.

## Requirements

- Python 3.11; standard library only
- Ollama Cloud OpenAI-compatible endpoint access
- A locally configured `.env` based on `.env.example`

Keep the API key in `.env` on the backend machine. Do not put it in frontend code or send it in the handoff ZIP.

## Start the backend

Run `start-demo.bat`, or from PowerShell:

```powershell
$python="$env:LOCALAPPDATA\Programs\Python\Python311\python.exe"
& $python server.py
```

The service listens on `http://localhost:8787`. See [INTEGRATION.md](INTEGRATION.md) for the frontend contract.

## Included data and privacy

`mrta_demo.sqlite` is ready to use. The raw employee CSV is not included; SQLite contains only aggregate headcounts by department. Secret documents and raw CSV files are not included. The five bundled documents are mock data and support policy lookup. Database reads are role-filtered and read-only.

The bundled `docs/` folder and database make the runtime independent of the original MRTA-wiki download. `build_db.py` is included for reference, but rebuilding the database requires the original `MRTA-wiki/demo-data/catalog.json` and CSV files, with `MRTA_SOURCE_ROOT` set to that project root.

## Verify

With the included database, run:

```powershell
& $python -m unittest test_tools.py
```

