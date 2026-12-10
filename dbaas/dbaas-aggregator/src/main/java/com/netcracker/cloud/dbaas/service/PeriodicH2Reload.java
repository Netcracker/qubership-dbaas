package com.netcracker.cloud.dbaas.service;

import com.netcracker.cloud.dbaas.repositories.dbaas.DatabaseDbaasRepository;
import com.netcracker.cloud.dbaas.repositories.dbaas.PhysicalDatabaseDbaasRepository;
import io.agroal.api.AgroalDataSource;
import io.quarkus.scheduler.Scheduled;
import jakarta.enterprise.context.ApplicationScoped;
import jakarta.inject.Inject;
import jakarta.transaction.Transactional;
import lombok.extern.slf4j.Slf4j;

import java.sql.SQLException;

@Slf4j
@ApplicationScoped
public class PeriodicH2Reload {

    @Inject
    DatabaseDbaasRepository databaseDbaasRepository;
    @Inject
    PhysicalDatabaseDbaasRepository physicalDatabaseDbaasRepository;
    @Inject
    AgroalDataSource dataSource;

    @Scheduled(every = "${dbaas.h2.sync.every}s")
    @Transactional
    public void refreshH2Periodically() throws SQLException {
        log.debug("Running periodic h2 synchronization with pg");
        // The transaction keeps this connection until it ends, so requests to PostgreSQL instance do not wait for the pool
        // while they hold the repository mutex.
        dataSource.getConnection().close();
        synchronized (databaseDbaasRepository.getMutex()) {
            databaseDbaasRepository.reloadH2Cache();
        }
        synchronized (physicalDatabaseDbaasRepository.getMutex()) {
            physicalDatabaseDbaasRepository.reloadH2Cache();
        }
    }
}
