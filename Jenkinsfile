// Builds and tests first and swaps after. The read CVs live in the "cvs" volume and survive releases.
pipeline {
    agent any
    options { disableConcurrentBuilds(); timestamps() }
    environment {
        COMPOSE = 'docker compose -p yenya-cv-reader -f docker-compose.prod.yml'
        STARTED = sh(script: 'date -u +%FT%T', returnStdout: true).trim()
    }
    stages {
        stage('Build') {
            steps {
                sh '[ "$(df --output=avail -BG / | tail -1 | tr -dc 0-9)" -ge 3 ] || { echo "Less than 3 GB of disk is free."; exit 1; }'
                sh 'docker tag yenya_cv_reader:latest yenya_cv_reader:previous || true'
                sh 'CV_READER_TOKEN=unused-while-building $COMPOSE build'
            }
        }
        stage('Deploy') {
            steps {
                // The API's .env is the one place the token is kept.
                sh '''#!/bin/bash
                    set -euo pipefail
                    export CV_READER_TOKEN=$(docker exec yenya_api sh -c 'sed -n "s/^CV_READER_TOKEN=//p" .env' | tail -1 | tr -d "\\"'\\r")
                    $COMPOSE up -d --no-build
                '''
            }
        }
        stage('Check') {
            steps { sh 'for i in $(seq 30); do docker exec yenya_cv_reader cv-reader health && exit 0; sleep 2; done; docker logs --tail 30 yenya_cv_reader; exit 1' }
        }
    }
    post { always { sh 'docker image prune -f; ./clean-build-cache.sh "$STARTED"' } }
}
