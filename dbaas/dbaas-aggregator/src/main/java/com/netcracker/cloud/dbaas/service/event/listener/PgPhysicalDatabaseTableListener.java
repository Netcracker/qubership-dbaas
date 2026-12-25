package com.netcracker.cloud.dbaas.service.event.listener;


import com.netcracker.cloud.dbaas.repositories.dbaas.PhysicalDatabaseDbaasRepository;
import io.agroal.api.AgroalDataSource;

import java.util.UUID;

public class PgPhysicalDatabaseTableListener extends AbstractPgTableListener {

    private PhysicalDatabaseDbaasRepository physicalDatabaseDbaasRepository;

    public PgPhysicalDatabaseTableListener(AgroalDataSource dataSource,
                                           PhysicalDatabaseDbaasRepository physicalDatabaseDbaasRepository) {
        this.dataSource = dataSource;
        this.physicalDatabaseDbaasRepository = physicalDatabaseDbaasRepository;
        this.connectionStatement = "LISTEN physical_database_table_changes_event";
    }

    @Override
    protected void reloadH2Cache(UUID id) {
        physicalDatabaseDbaasRepository.reloadH2Cache(id.toString());
    }

    @Override
    protected String tableName() {
        return "physical database";
    }
}
