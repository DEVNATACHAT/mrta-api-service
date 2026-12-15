FROM python:3.12-alpine
WORKDIR /app

COPY server.py agent.py tools.py build_db.py test_tools.py mrta_demo.sqlite ./
COPY docs ./docs

ENV BIND_HOST=0.0.0.0 \
    PORT=8787 \
    PYTHONUNBUFFERED=1

EXPOSE 8787
USER nobody
CMD ["python3", "server.py"]
