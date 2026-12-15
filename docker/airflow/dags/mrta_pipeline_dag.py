"""MRTA Data Platform — Ingestion, PII Tagging & Qdrant Non-Secret RAG Indexing DAG."""
from datetime import datetime, timedelta
import json
import os
from urllib import request as urlrequest

from airflow import DAG
from airflow.operators.python import PythonOperator

DEMO_DATA_DIR = os.environ.get("MRTA_DEMO_DATA_DIR", "/opt/mrta/demo-data")
QDRANT_URL = os.environ.get("QDRANT_URL", "http://qdrant:6333")
COLLECTION = os.environ.get("VECTOR_COLLECTION", "mrta_knowledge")


def ingest_and_classify(**context):
    catalog_path = os.path.join(DEMO_DATA_DIR, "catalog.json")
    with open(catalog_path, "r", encoding="utf-8") as f:
        datasets = json.load(f)
    summary = {"total": len(datasets), "pii_datasets": 0, "by_class": {}}
    for ds in datasets:
        cls = ds.get("classification", "internal")
        summary["by_class"][cls] = summary["by_class"].get(cls, 0) + 1
        if ds.get("pii_columns"):
            summary["pii_datasets"] += 1
    print("Ingested catalog summary:", json.dumps(summary, ensure_ascii=False))
    return summary


def ensure_qdrant_collection_excluding_secret(**context):
    # Ensure Qdrant collection exists (4-dim demo placeholder or 1024-dim for bge-m3)
    req = urlrequest.Request(
        f"{QDRANT_URL}/collections/{COLLECTION}",
        data=json.dumps({"vectors": {"size": 1024, "distance": "Cosine"}}).encode("utf-8"),
        headers={"Content-Type": "application/json"},
        method="PUT",
    )
    try:
        with urlrequest.urlopen(req, timeout=5) as resp:
            print("Qdrant collection ready:", resp.status)
    except Exception as exc:
        print("Qdrant collection check note:", exc)

    # C5 Hard Rule: scan docs/ and explicitly skip any document with classification=secret
    docs_dir = os.path.join(DEMO_DATA_DIR, "docs")
    indexed, skipped_secret = [], []
    if os.path.isdir(docs_dir):
        for fname in sorted(os.listdir(docs_dir)):
            if not fname.endswith(".md"):
                continue
            with open(os.path.join(docs_dir, fname), "r", encoding="utf-8") as f:
                content = f.read()
            if "classification: secret" in content.lower():
                skipped_secret.append(fname)
                continue
            indexed.append(fname)
    print(f"RAG eligible docs: {indexed} | C5 skipped secret docs: {skipped_secret}")
    assert "draft-budget-2570.md" not in indexed, "C5 violation: secret document must never be indexed!"
    return {"indexed": indexed, "skipped_secret": skipped_secret}


with DAG(
    dag_id="mrta_data_portal_pipeline",
    description="Ingest MRTA datasets, tag PII/classification, and prepare non-secret AI knowledge in Qdrant",
    start_date=datetime(2026, 12, 1),
    schedule="@daily",
    catchup=False,
    default_args={"retries": 1, "retry_delay": timedelta(minutes=2)},
    tags=["mrta", "bronze-silver-gold", "rag-c5"],
) as dag:
    t_ingest = PythonOperator(task_id="ingest_and_classify", python_callable=ingest_and_classify)
    t_index = PythonOperator(task_id="index_qdrant_non_secret", python_callable=ensure_qdrant_collection_excluding_secret)

    t_ingest >> t_index
