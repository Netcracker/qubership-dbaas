package com.netcracker.cloud.dbaas.service.event.listener;

import com.netcracker.cloud.dbaas.repositories.dbaas.DatabaseDbaasRepository;
import io.agroal.api.AgroalDataSource;

import java.util.UUID;

public class PgDatabaseTableListener extends AbstractPgTableListener {

    private final DatabaseDbaasRepository databaseDbaasRepository;

    public PgDatabaseTableListener(AgroalDataSource dataSource,
                                   DatabaseDbaasRepository databaseDbaasRepository) {
        this.databaseDbaasRepository = databaseDbaasRepository;
        this.dataSource = dataSource;
        this.connectionStatement = "LISTEN database_table_changes_event";
    }

    @Override
    protected void reloadH2Cache(UUID id) {
        databaseDbaasRepository.reloadH2Cache(id);
    }

    @Override
    protected String tableName() {
        return "database";
    }
}
