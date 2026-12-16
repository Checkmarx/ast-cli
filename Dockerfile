FROM checkmarx/bash:5.3-r15-180ae181803102@sha256:180ae18180310282a78f0e0940e1344ce7cdfaa95e102d21c9fae427cdd89b4e
USER nonroot

COPY cx /app/bin/cx 
 
ENTRYPOINT ["/app/bin/cx"] 

HEALTHCHECK NONE
