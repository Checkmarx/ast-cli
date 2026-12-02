FROM checkmarx/bash:5.3-r15-7430e3c3d86dd5@sha256:7430e3c3d86dd5d5d2d6f05b68e1cad93cc6607f221d7de7b9b98595989f4640
USER nonroot

COPY cx /app/bin/cx 
 
ENTRYPOINT ["/app/bin/cx"] 

HEALTHCHECK NONE
