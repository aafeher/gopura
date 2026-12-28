# The image of the sign-in engine: the official release, prepared for PostgreSQL. Then it starts faster and does
# not have to change its program files. The context is this folder: docker build keycloak
FROM quay.io/keycloak/keycloak:26.8.4@sha256:d6fa62cdbf02f731d58ecc23d26dc90d3696a7bd839d6452189ad19b454bb165
# The look of the pages: styles, images and texts.
COPY --chown=1000:0 theme /opt/keycloak/themes
# These are fixed in the image. compose.yaml sets the others. The vault reads
# passwords from files, KC_VAULT_DIR names their folder.
ENV KC_DB=postgres KC_HEALTH_ENABLED=true KC_VAULT=file
RUN ["/opt/keycloak/bin/kc.sh", "build"]
USER 1000:0
# The image has no HTTP client. The answer says that the start is complete, not whether the database can be reached.
HEALTHCHECK --interval=10s --timeout=5s --start-period=180s --start-interval=2s CMD ["bash", "-c", "exec 3<>/dev/tcp/127.0.0.1/9000 && printf 'GET /health/ready HTTP/1.0\\r\\n\\r\\n' >&3 && read -r _ code _ <&3 && [[ $code == 200 ]]"]
CMD ["start", "--optimized"]
