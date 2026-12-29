package com.netcracker.cloud.dbaas.service.event.listener;

import com.netcracker.cloud.dbaas.repositories.dbaas.DatabaseRegistryDbaasRepository;
import io.agroal.api.AgroalDataSource;

import java.util.UUID;

public class PgClassifierTableListener extends AbstractPgTableListener {

    private final DatabaseRegistryDbaasRepository databaseRegistryDbaasRepository;

    public PgClassifierTableListener(AgroalDataSource dataSource,
                                     DatabaseRegistryDbaasRepository databaseRegistryDbaasRepository) {
        this.databaseRegistryDbaasRepository = databaseRegistryDbaasRepository;
        this.dataSource = dataSource;
        this.connectionStatement = "LISTEN classifier_table_changes_event";
    }

    @Override
    protected void reloadH2Cache(UUID id) {
        databaseRegistryDbaasRepository.reloadDatabaseRegistryH2Cache(id);
    }

    @Override
    protected String tableName() {
        return "classifier";
    }
}
