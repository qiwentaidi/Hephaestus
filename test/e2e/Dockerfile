FROM alpine:3.24
RUN apk add --no-cache python3 curl
WORKDIR /app
COPY normal.py honeypot.py c2.py /app/
CMD ["python3", "/app/normal.py"]
