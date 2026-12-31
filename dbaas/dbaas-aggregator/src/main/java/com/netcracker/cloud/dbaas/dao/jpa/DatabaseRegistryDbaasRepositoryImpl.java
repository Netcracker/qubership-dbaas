package com.netcracker.cloud.dbaas.dao.jpa;

import com.netcracker.cloud.dbaas.dto.backupV2.Filter;
import com.netcracker.cloud.dbaas.entity.pg.Database;
import com.netcracker.cloud.dbaas.entity.pg.DatabaseRegistry;
import com.netcracker.cloud.dbaas.repositories.dbaas.DatabaseRegistryDbaasRepository;
import com.netcracker.cloud.dbaas.repositories.h2.H2DatabaseRegistryRepository;
import com.netcracker.cloud.dbaas.repositories.h2.H2DatabaseRepository;
import com.netcracker.cloud.dbaas.repositories.pg.jpa.DatabaseRegistryRepository;
import com.netcracker.cloud.dbaas.repositories.pg.jpa.DatabasesRepository;
import io.quarkus.narayana.jta.QuarkusTransaction;
import jakarta.enterprise.context.ApplicationScoped;
import jakarta.persistence.EntityManager;
import jakarta.transaction.Transactional;
import lombok.extern.slf4j.Slf4j;
import net.jodah.failsafe.Failsafe;
import net.jodah.failsafe.RetryPolicy;
import org.apache.commons.lang.StringUtils;

import javax.annotation.Nullable;
import java.time.Duration;
import java.time.OffsetDateTime;
import java.util.*;
import java.util.concurrent.Callable;
import java.util.function.Function;
import java.util.stream.Collectors;

import static com.netcracker.cloud.dbaas.Constants.*;
import static com.netcracker.cloud.dbaas.config.ServicesConfig.DBAAS_REPOSITORIES_MUTEX;
import static com.netcracker.cloud.dbaas.service.DBaaService.getDatabaseName;
import static jakarta.transaction.Transactional.TxType.REQUIRES_NEW;


@Slf4j
@ApplicationScoped
@Transactional
public class DatabaseRegistryDbaasRepositoryImpl implements DatabaseRegistryDbaasRepository {
    private static final RetryPolicy<Void> H2_DELETE_RETRY_POLICY =
            new RetryPolicy<Void>().withMaxRetries(2).withDelay(Duration.ofSeconds(1));

    private DatabasesRepository databasesRepository;

    private H2DatabaseRepository h2DatabaseRepository;
    private DatabaseRegistryRepository databaseRegistryRepository;
    private H2DatabaseRegistryRepository h2DatabaseRegistryRepository;

    public DatabaseRegistryDbaasRepositoryImpl(DatabasesRepository databasesRepository,
                                               H2DatabaseRepository h2DatabaseRepository,
                                               DatabaseRegistryRepository databaseRegistryRepository,
                                               H2DatabaseRegistryRepository h2DatabaseRegistryRepository) {
        this.databasesRepository = databasesRepository;
        this.h2DatabaseRepository = h2DatabaseRepository;
        this.databaseRegistryRepository = databaseRegistryRepository;
        this.h2DatabaseRegistryRepository = h2DatabaseRegistryRepository;
    }

    public Object getMutex() {
        return DBAAS_REPOSITORIES_MUTEX;
    }

    public List<DatabaseRegistry> findAnyLogDbRegistryTypeByNamespace(String namespace) {
        log.debug("Search all logical databases registry by namespace={}", namespace);
        List<DatabaseRegistry> databaseList = doGet(() -> databaseRegistryRepository.findByNamespace(namespace), ex -> {
            log.debug("Catch exception = {} while trying to find logical databases Registry by namespace in Postgre, go to h2 database", ex.getMessage());
            return h2DatabaseRegistryRepository.findByNamespace(namespace).stream().map(com.netcracker.cloud.dbaas.entity.h2.DatabaseRegistry::asPgEntity).toList();
        });
        log.debug("Was found {} logical database registry in namespace={}", databaseList.size(), namespace);
        return databaseList;
    }

    @Override
    public List<DatabaseRegistry> findChangedSince(OffsetDateTime sinceTs, UUID sinceId, int limit) {
        // PG-only: the rotation marker (last_rotated_at) is not mirrored to H2, so there is no H2 fallback.
        // If Postgres is unavailable the operator poller simply retries on its next tick.
        return databaseRegistryRepository.findChangedSince(sinceTs, sinceId, limit);
    }

    @Override
    public Optional<DatabaseRegistry> latestChange() {
        return databaseRegistryRepository.latestChange();
    }

    @Override
    public List<DatabaseRegistry> findAnyLogDbTypeByNameAndOptionalParams(String name, @Nullable String namespace) {
        log.debug("Search all logical databases by namespace={} and name={}", namespace, name);
        List<DatabaseRegistry> databaseList;
        if (StringUtils.isNotBlank(namespace)) {
            List<DatabaseRegistry> databaseRegistries = findAnyLogDbRegistryTypeByNamespace(namespace);
            databaseList = databaseRegistries.stream()
                    .filter(databaseRegistry -> name.equals(databaseRegistry.getName()))
                    .toList();
        } else {
            databaseList = doGet(() -> databasesRepository.findAnyLogDbTypeByName(name), ex -> {
                log.debug("Catch exception = {} while trying to find logical database by namespace in Postgre, go to h2 database", ex.getMessage());
                return h2DatabaseRepository.findAnyLogDbTypeByName(name).stream().map(com.netcracker.cloud.dbaas.entity.h2.Database::asPgEntity).toList();
            }).stream().map(Database::getDatabaseRegistry).flatMap(List::stream).toList();
        }
        log.debug("Was found {} logical database in namespace={} with name={}", databaseList.size(), namespace, name);
        return databaseList;
    }

    @Override
    public List<DatabaseRegistry> findInternalDatabaseRegistryByNamespace(String namespace) {
        log.debug("Search internal logical databaseRegistries by namespace {}", namespace);
        List<DatabaseRegistry> databaseRegistries = doGet(() -> databaseRegistryRepository.findByNamespace(namespace), ex -> {
            log.debug("Catch exception = {} while trying to find internal logical database by namespace in Postgre, go to h2 database",
                    ex.getMessage());
            return h2DatabaseRegistryRepository.findByNamespace(namespace).stream().map(com.netcracker.cloud.dbaas.entity.h2.DatabaseRegistry::asPgEntity).toList();
        });
        List<DatabaseRegistry> databaseRegistriesList = databaseRegistries.stream()
                .filter(database -> !database.getDatabase().isExternallyManageable())
                .collect(Collectors.toList());
        log.debug("Was found {} internal logical databaseRegistries in namespace={}", databaseRegistriesList.size(), namespace);
        return databaseRegistriesList;
    }

    @Override
    public DatabaseRegistry saveExternalDatabase(DatabaseRegistry databaseRegistry) {
        log.debug("Save external manageable logical database with classifier {} and type={}", databaseRegistry.getClassifier(), databaseRegistry.getType());
        return save(databaseRegistry);
    }

    @Override
    public DatabaseRegistry saveInternalDatabase(DatabaseRegistry databaseRegistry) {
        String dbName = getDatabaseName(databaseRegistry);
        if (databaseRegistry.isExternallyManageable()) {
            throw new RuntimeException(String.format("Unable to save database %s, because flag external manageable should be false", dbName));
        }
        if (StringUtils.isBlank(databaseRegistry.getAdapterId())) {
            throw new RuntimeException(String.format("Unable to save database %s, because adapterId=%s is null or empty", dbName, databaseRegistry.getAdapterId()));
        }
        if (StringUtils.isBlank(databaseRegistry.getPhysicalDatabaseId())) {
            throw new RuntimeException(String.format("Unable to save database %s, because physicalDbId=%s is null or empty", dbName, databaseRegistry.getPhysicalDatabaseId()));
        }
        log.debug("Save internal logical database with classifier {} and type {}", databaseRegistry.getClassifier(), databaseRegistry.getType());
        return save(databaseRegistry);
    }

    @Override
    public DatabaseRegistry saveAnyTypeLogDb(DatabaseRegistry databaseRegistry) {
        log.debug("Save logical database with classifier {} and type {}", databaseRegistry.getClassifier(), databaseRegistry.getType());
        return save(databaseRegistry);
    }

    public List<DatabaseRegistry> findAllTenantDatabasesInNamespace(String namespace) {
        return databaseRegistryRepository.findByNamespace(namespace).stream()
                .filter(dbr -> SCOPE_VALUE_TENANT.equals(dbr.getClassifier().get(SCOPE))).toList();

    }

    public List<DatabaseRegistry> findAllTransactionalDatabaseRegistries(String namespace) {
        return databaseRegistryRepository.findAllByNamespaceAndDatabase_BgVersionNull(namespace);
    }

    @Override
    public List<DatabaseRegistry> findAllDatabasesByFilter(List<Filter> filters) {
        return databaseRegistryRepository.findAllDatabasesByFilter(filters);
    }

    @Override
    public void delete(DatabaseRegistry databaseRegistry) {
        UUID databaseRegistryId = databaseRegistry.getId();
        log.debug("Delete database registry with id={}", databaseRegistryId);
        // Delete from Postgres outside the monitor; hold DBAAS_REPOSITORIES_MUTEX only for the H2 mirror.
        // The monitor must never wrap a Postgres write — see save() for the cross-layer deadlock it caused.
        deleteDatabase(databaseRegistryId);
        synchronized (getMutex()) {
            Failsafe.with(H2_DELETE_RETRY_POLICY).run(() -> safeDeleteAndFlushDatabaseRegistry(databaseRegistryId));
        }
    }

    private void deleteDatabase(UUID databaseRegistryId) {
        Optional<DatabaseRegistry> databaseRegistry = databaseRegistryRepository.findByIdOptional(databaseRegistryId);
        if (databaseRegistry.isPresent() && databaseRegistry.get().getDatabase() != null) {
            deleteDatabase(databaseRegistry.get().getDatabase().getId(), databaseRegistry.get().getId());
        }
    }

    private void deleteDatabase(UUID databaseId, UUID databaseRegistryId) {
        if (databaseId == null) {
            return;
        }
        Database database = databasesRepository.findByIdOptional(databaseId).orElseThrow();
        DatabaseRegistry databaseRegistry = database.getDatabaseRegistry().stream()
                .filter(dbReg -> dbReg.getId().equals(databaseRegistryId)).findFirst().orElseThrow();

        database.getDatabaseRegistry().remove(databaseRegistry);
        if (database.getDatabaseRegistry().isEmpty()) {
            databasesRepository.delete(database);
        } else {
            databasesRepository.persist(database);
        }
    }

    @Override
    public void deleteExternalDatabases(List<Database> databases, String namespace) {
        List<DatabaseRegistry> databaseRegistries = databases.stream().filter(Database::isExternallyManageable).flatMap(d -> d.getDatabaseRegistry().stream()).toList();
        long count = 0;
        for (DatabaseRegistry databaseRegistry : databaseRegistries) {
            try {
                delete(databaseRegistry);
                log.info("External database registry in {} with classifier {} was dropped", namespace, databaseRegistry.getClassifier());
                count++;
            } catch (Exception ex) {
                log.error("Error happened during dropping external database registry id {}, with message {}", databaseRegistry.getId(), ex.getMessage(), ex);
            }
        }

        log.info("Was successfully dropped {} external logical databases in namespace={}", count, namespace);
    }


    @Override
    public Optional<DatabaseRegistry> findDatabaseRegistryById(UUID id) {
        return doGet(() -> databaseRegistryRepository.findByIdOptional(id), ex -> {
            log.debug("Catch exception = {} while trying to find database registry by id in Postgresql, go to h2 database",
                    ex.getMessage());
            return h2DatabaseRegistryRepository.findByIdOptional(id).map(com.netcracker.cloud.dbaas.entity.h2.DatabaseRegistry::asPgEntity);
        });
    }

    @Override
    public List<DatabaseRegistry> findExternalDatabaseRegistryByNamespace(String namespace) {
        log.debug("Search external logical database registries with namespace {}", namespace);
        List<DatabaseRegistry> databaseRegistries = doGet(() -> databaseRegistryRepository.findByNamespace(namespace),
                ex -> {
                    log.debug("Catch exception = {} while trying to find external logical database in Postgre, go to h2 database",
                            ex.getMessage());
                    return h2DatabaseRegistryRepository.findByNamespace(namespace).stream().map(com.netcracker.cloud.dbaas.entity.h2.DatabaseRegistry::asPgEntity).toList();
                });
        List<DatabaseRegistry> externalDatabases = databaseRegistries.stream()
                .filter(db -> db.getDatabase().isExternallyManageable()).collect(Collectors.toList());
        log.debug("Was found {} external logical database with namespace {}", externalDatabases.size(), namespace);
        return externalDatabases;
    }

    @Override
    public List<DatabaseRegistry> findAllInternalDatabases() {
        List<DatabaseRegistry> databases = doGet(() -> databaseRegistryRepository.listAll(), ex -> {
            log.debug("Catch exception = {} while trying to find internal logical databases in Postgre, go to h2 database",
                    ex.getMessage());
            return h2DatabaseRegistryRepository.listAll().stream().map(com.netcracker.cloud.dbaas.entity.h2.DatabaseRegistry::asPgEntity).toList();
        });
        List<DatabaseRegistry> databaseList = databases.stream()
                .filter(database -> !database.isExternallyManageable())
                .collect(Collectors.toList());

        log.debug("Was found {} all internal logical databases", databaseList.size());
        return databaseList;
    }

    @Override
    public List<DatabaseRegistry> findAllDatabaseRegistersAnyLogType() {
        List<DatabaseRegistry> databases = doGet(() -> databaseRegistryRepository.listAll(), ex -> {
            log.debug("Catch exception = {} while trying to find all logical databases in postgresql, go to h2 database",
                    ex.getMessage());
            return h2DatabaseRegistryRepository.listAll().stream().map(com.netcracker.cloud.dbaas.entity.h2.DatabaseRegistry::asPgEntity).toList();

        });
        log.debug("Was found {} database any logical type", databases.size());
        return databases;
    }

    @Override
    public List<DatabaseRegistry> findAllDatabasesAnyLogTypeFromCache() {
        List<DatabaseRegistry> databaseRegistries = h2DatabaseRegistryRepository.listAll().stream().map(com.netcracker.cloud.dbaas.entity.h2.DatabaseRegistry::asPgEntity).toList();
        log.debug("Was found {} database any logical type", databaseRegistries.size());
        return databaseRegistries;
    }

    @Override
    public List<DatabaseRegistry> saveAll(List<DatabaseRegistry> databaseList) {
        return databaseList.stream().map(this::save).toList();
    }

    @Override
    public Optional<DatabaseRegistry> getDatabaseByClassifierAndType(Map<String, Object> classifier, String type) {
        return doGet(() -> databaseRegistryRepository.findDatabaseRegistryByClassifierAndType(new TreeMap<>(classifier), type), ex -> {
            log.debug("Catch exception = {} while trying to find logical databases by classifier and type in Postgre, go to h2 database", ex.getMessage());
            return h2DatabaseRegistryRepository.findDatabaseRegistryByClassifierAndType(new TreeMap<>(classifier), type).map(com.netcracker.cloud.dbaas.entity.h2.DatabaseRegistry::asPgEntity);
        });
    }

    @Override
    public DatabaseRegistry getDatabaseByOldClassifierAndType(Map<String, Object> classifier, String type) {
        return doGet(() -> databasesRepository.findByOldClassifierAndType(new TreeMap<>(classifier), type).getDatabaseRegistry().get(0), ex -> {
            log.debug("Catch exception = {} while trying to find logical databases by classifier and type in Postgre, go to h2 database", ex.getMessage());
            return h2DatabaseRepository.findByOldClassifierAndType(new TreeMap<>(classifier), type).map(db -> db.getDatabaseRegistry().get(0).asPgEntity()).orElse(null);
        });
    }

    public void reloadDatabaseRegistryH2Cache(UUID databaseRegistryId) {
        log.debug("reload in h2 databaseRegistry with id= {}", databaseRegistryId);
        Optional<DatabaseRegistry> databaseRegistry = databaseRegistryRepository.findByIdOptional(databaseRegistryId);
        synchronized (getMutex()) {
            safeDeleteAndFlushDatabaseRegistry(databaseRegistryId);
            databaseRegistry.ifPresent(value -> QuarkusTransaction.requiringNew().run(() -> {
                log.debug("save in h2 databaseRegistry= {}", value);
                h2DatabaseRepository.findByIdOptional(value.getDatabase().getId()).ifPresentOrElse(
                        db -> {
                            db.getDatabaseRegistry().add(value.asH2Entity(db));
                            h2DatabaseRepository.merge(db);
                        },
                        () -> h2DatabaseRepository.merge(value.getDatabase().asH2Entity())
                );
            }));
            log.info("finished reload in databaseregistry with id = {}", databaseRegistryId);
        }
    }

    public List<DatabaseRegistry> findAllVersionedDatabaseRegistries(String namespace) {
        return databaseRegistryRepository.findAllByNamespaceAndDatabase_BgVersionNotNull(namespace);
    }

    private DatabaseRegistry save(DatabaseRegistry databaseRegistry) {
        if (databaseRegistry.getConnectionProperties() != null) {
            databaseRegistry.getConnectionProperties().stream().filter(cp -> cp.containsKey(ROLE)).forEach(cp -> cp.put(ROLE, ((String) cp.get(ROLE)).toLowerCase()));
        }
        log.debug("save classifier = {}", databaseRegistry);
        // No getMutex() here: DBAAS_REPOSITORIES_MUTEX guards the in-memory H2 cache, and this method only
        // writes Postgres. Holding the monitor across the Hibernate flush let one caller wait on the monitor
        // while another thread's open transaction held a conflicting row lock — a deadlock spanning the JVM
        // monitor and a Postgres row lock that neither side could detect. Postgres serializes the write itself;
        // the H2 mirror is refreshed asynchronously by the classifier table listener.
        Database savedDatabase = databaseRegistry.getDatabase();
        if (databaseRegistry.getId() == null) {
            databasesRepository.persistAndFlush(savedDatabase);
        } else {
            EntityManager entityManager = databasesRepository.getEntityManager();
            savedDatabase = entityManager.merge(savedDatabase);
            entityManager.flush();
        }
        Optional<DatabaseRegistry> savedDatabaseRegistry = savedDatabase.getDatabaseRegistry().stream()
                .filter(v -> v.getClassifier().equals(databaseRegistry.getClassifier())).findFirst();
        log.debug("saved classifier = {}", savedDatabaseRegistry);
        return savedDatabaseRegistry.orElseThrow();
    }

    private <T> T doGet(Callable<T> action, Function<Exception, T> rollback) {
        try {
            return action.call();
        } catch (Exception e) {
            synchronized (getMutex()) {
                return QuarkusTransaction.requiringNew().call(() -> rollback.apply(e));
            }
        }
    }

    @Transactional(REQUIRES_NEW)
    protected void safeDeleteAndFlushDatabaseRegistry(UUID databaseRegistryId) {
        Optional<com.netcracker.cloud.dbaas.entity.h2.DatabaseRegistry> databaseRegistryOptional = h2DatabaseRegistryRepository.findByIdOptional(databaseRegistryId);
        if (databaseRegistryOptional.isEmpty()) {
            return;
        }
        com.netcracker.cloud.dbaas.entity.h2.DatabaseRegistry databaseRegistry = databaseRegistryOptional.get();

        com.netcracker.cloud.dbaas.entity.h2.Database database = databaseRegistry.getDatabase();

        database.getDatabaseRegistry().remove(databaseRegistry);
        if (database.getDatabaseRegistry().isEmpty()) {
            h2DatabaseRepository.deleteById(database.getId());
        } else {
            h2DatabaseRepository.persist(database);
        }

        log.debug("delete in h2 database registry with id= {}", databaseRegistryId);
        h2DatabaseRepository.flush();
    }

}
