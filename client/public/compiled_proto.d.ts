import * as $protobuf from "protobufjs";
import Long = require("long");
/** Namespace companies. */
export namespace companies {

    /** Properties of a CompanyProtoRow. */
    interface ICompanyProtoRow {

        /** CompanyProtoRow id */
        id?: (number|null);

        /** CompanyProtoRow name */
        name?: (string|null);

        /** CompanyProtoRow legalId */
        legalId?: (string|null);

        /** CompanyProtoRow companyType */
        companyType?: (companies.CompanyProtoRow.CompanyType|null);

        /** CompanyProtoRow createdAtUnixMs */
        createdAtUnixMs?: (number|Long|null);

        /** CompanyProtoRow updatedAtUnixMs */
        updatedAtUnixMs?: (number|Long|null);
    }

    /** Represents a CompanyProtoRow. */
    class CompanyProtoRow implements ICompanyProtoRow {

        /**
         * Constructs a new CompanyProtoRow.
         * @param [properties] Properties to set
         */
        constructor(properties?: companies.ICompanyProtoRow);

        /** CompanyProtoRow id. */
        public id: number;

        /** CompanyProtoRow name. */
        public name: string;

        /** CompanyProtoRow legalId. */
        public legalId: string;

        /** CompanyProtoRow companyType. */
        public companyType: companies.CompanyProtoRow.CompanyType;

        /** CompanyProtoRow createdAtUnixMs. */
        public createdAtUnixMs: (number|Long);

        /** CompanyProtoRow updatedAtUnixMs. */
        public updatedAtUnixMs: (number|Long);

        /**
         * Creates a new CompanyProtoRow instance using the specified properties.
         * @param [properties] Properties to set
         * @returns CompanyProtoRow instance
         */
        public static create(properties?: companies.ICompanyProtoRow): companies.CompanyProtoRow;

        /**
         * Encodes the specified CompanyProtoRow message. Does not implicitly {@link companies.CompanyProtoRow.verify|verify} messages.
         * @param message CompanyProtoRow message or plain object to encode
         * @param [writer] Writer to encode to
         * @returns Writer
         */
        public static encode(message: companies.ICompanyProtoRow, writer?: $protobuf.Writer): $protobuf.Writer;

        /**
         * Encodes the specified CompanyProtoRow message, length delimited. Does not implicitly {@link companies.CompanyProtoRow.verify|verify} messages.
         * @param message CompanyProtoRow message or plain object to encode
         * @param [writer] Writer to encode to
         * @returns Writer
         */
        public static encodeDelimited(message: companies.ICompanyProtoRow, writer?: $protobuf.Writer): $protobuf.Writer;

        /**
         * Decodes a CompanyProtoRow message from the specified reader or buffer.
         * @param reader Reader or buffer to decode from
         * @param [length] Message length if known beforehand
         * @returns CompanyProtoRow
         * @throws {Error} If the payload is not a reader or valid buffer
         * @throws {$protobuf.util.ProtocolError} If required fields are missing
         */
        public static decode(reader: ($protobuf.Reader|Uint8Array), length?: number): companies.CompanyProtoRow;

        /**
         * Decodes a CompanyProtoRow message from the specified reader or buffer, length delimited.
         * @param reader Reader or buffer to decode from
         * @returns CompanyProtoRow
         * @throws {Error} If the payload is not a reader or valid buffer
         * @throws {$protobuf.util.ProtocolError} If required fields are missing
         */
        public static decodeDelimited(reader: ($protobuf.Reader|Uint8Array)): companies.CompanyProtoRow;

        /**
         * Verifies a CompanyProtoRow message.
         * @param message Plain object to verify
         * @returns `null` if valid, otherwise the reason why it is not
         */
        public static verify(message: { [k: string]: any }): (string|null);

        /**
         * Creates a CompanyProtoRow message from a plain object. Also converts values to their respective internal types.
         * @param object Plain object
         * @returns CompanyProtoRow
         */
        public static fromObject(object: { [k: string]: any }): companies.CompanyProtoRow;

        /**
         * Creates a plain object from a CompanyProtoRow message. Also converts values to other types if specified.
         * @param message CompanyProtoRow
         * @param [options] Conversion options
         * @returns Plain object
         */
        public static toObject(message: companies.CompanyProtoRow, options?: $protobuf.IConversionOptions): { [k: string]: any };

        /**
         * Converts this CompanyProtoRow to JSON.
         * @returns JSON object
         */
        public toJSON(): { [k: string]: any };

        /**
         * Gets the default type url for CompanyProtoRow
         * @param [typeUrlPrefix] your custom typeUrlPrefix(default "type.googleapis.com")
         * @returns The default type url
         */
        public static getTypeUrl(typeUrlPrefix?: string): string;
    }

    namespace CompanyProtoRow {

        /** CompanyType enum. */
        enum CompanyType {
            COMPANY_TYPE_PRIVATE = 0,
            COMPANY_TYPE_INCORPORATED = 1
        }
    }

    /** Properties of a CompaniesProto. */
    interface ICompaniesProto {

        /** CompaniesProto companies */
        companies?: (companies.ICompanyProtoRow[]|null);
    }

    /** Represents a CompaniesProto. */
    class CompaniesProto implements ICompaniesProto {

        /**
         * Constructs a new CompaniesProto.
         * @param [properties] Properties to set
         */
        constructor(properties?: companies.ICompaniesProto);

        /** CompaniesProto companies. */
        public companies: companies.ICompanyProtoRow[];

        /**
         * Creates a new CompaniesProto instance using the specified properties.
         * @param [properties] Properties to set
         * @returns CompaniesProto instance
         */
        public static create(properties?: companies.ICompaniesProto): companies.CompaniesProto;

        /**
         * Encodes the specified CompaniesProto message. Does not implicitly {@link companies.CompaniesProto.verify|verify} messages.
         * @param message CompaniesProto message or plain object to encode
         * @param [writer] Writer to encode to
         * @returns Writer
         */
        public static encode(message: companies.ICompaniesProto, writer?: $protobuf.Writer): $protobuf.Writer;

        /**
         * Encodes the specified CompaniesProto message, length delimited. Does not implicitly {@link companies.CompaniesProto.verify|verify} messages.
         * @param message CompaniesProto message or plain object to encode
         * @param [writer] Writer to encode to
         * @returns Writer
         */
        public static encodeDelimited(message: companies.ICompaniesProto, writer?: $protobuf.Writer): $protobuf.Writer;

        /**
         * Decodes a CompaniesProto message from the specified reader or buffer.
         * @param reader Reader or buffer to decode from
         * @param [length] Message length if known beforehand
         * @returns CompaniesProto
         * @throws {Error} If the payload is not a reader or valid buffer
         * @throws {$protobuf.util.ProtocolError} If required fields are missing
         */
        public static decode(reader: ($protobuf.Reader|Uint8Array), length?: number): companies.CompaniesProto;

        /**
         * Decodes a CompaniesProto message from the specified reader or buffer, length delimited.
         * @param reader Reader or buffer to decode from
         * @returns CompaniesProto
         * @throws {Error} If the payload is not a reader or valid buffer
         * @throws {$protobuf.util.ProtocolError} If required fields are missing
         */
        public static decodeDelimited(reader: ($protobuf.Reader|Uint8Array)): companies.CompaniesProto;

        /**
         * Verifies a CompaniesProto message.
         * @param message Plain object to verify
         * @returns `null` if valid, otherwise the reason why it is not
         */
        public static verify(message: { [k: string]: any }): (string|null);

        /**
         * Creates a CompaniesProto message from a plain object. Also converts values to their respective internal types.
         * @param object Plain object
         * @returns CompaniesProto
         */
        public static fromObject(object: { [k: string]: any }): companies.CompaniesProto;

        /**
         * Creates a plain object from a CompaniesProto message. Also converts values to other types if specified.
         * @param message CompaniesProto
         * @param [options] Conversion options
         * @returns Plain object
         */
        public static toObject(message: companies.CompaniesProto, options?: $protobuf.IConversionOptions): { [k: string]: any };

        /**
         * Converts this CompaniesProto to JSON.
         * @returns JSON object
         */
        public toJSON(): { [k: string]: any };

        /**
         * Gets the default type url for CompaniesProto
         * @param [typeUrlPrefix] your custom typeUrlPrefix(default "type.googleapis.com")
         * @returns The default type url
         */
        public static getTypeUrl(typeUrlPrefix?: string): string;
    }
}

/** Namespace users. */
export namespace users {

    /** Properties of a UserProtoRow. */
    interface IUserProtoRow {

        /** UserProtoRow id */
        id?: (string|null);

        /** UserProtoRow email */
        email?: (string|null);

        /** UserProtoRow createdAtUnixMs */
        createdAtUnixMs?: (number|Long|null);

        /** UserProtoRow updatedAtUnixMs */
        updatedAtUnixMs?: (number|Long|null);

        /** UserProtoRow companyRoles */
        companyRoles?: ({ [k: string]: users.UserProtoRow.Role }|null);
    }

    /** Represents a UserProtoRow. */
    class UserProtoRow implements IUserProtoRow {

        /**
         * Constructs a new UserProtoRow.
         * @param [properties] Properties to set
         */
        constructor(properties?: users.IUserProtoRow);

        /** UserProtoRow id. */
        public id: string;

        /** UserProtoRow email. */
        public email: string;

        /** UserProtoRow createdAtUnixMs. */
        public createdAtUnixMs: (number|Long);

        /** UserProtoRow updatedAtUnixMs. */
        public updatedAtUnixMs: (number|Long);

        /** UserProtoRow companyRoles. */
        public companyRoles: { [k: string]: users.UserProtoRow.Role };

        /**
         * Creates a new UserProtoRow instance using the specified properties.
         * @param [properties] Properties to set
         * @returns UserProtoRow instance
         */
        public static create(properties?: users.IUserProtoRow): users.UserProtoRow;

        /**
         * Encodes the specified UserProtoRow message. Does not implicitly {@link users.UserProtoRow.verify|verify} messages.
         * @param message UserProtoRow message or plain object to encode
         * @param [writer] Writer to encode to
         * @returns Writer
         */
        public static encode(message: users.IUserProtoRow, writer?: $protobuf.Writer): $protobuf.Writer;

        /**
         * Encodes the specified UserProtoRow message, length delimited. Does not implicitly {@link users.UserProtoRow.verify|verify} messages.
         * @param message UserProtoRow message or plain object to encode
         * @param [writer] Writer to encode to
         * @returns Writer
         */
        public static encodeDelimited(message: users.IUserProtoRow, writer?: $protobuf.Writer): $protobuf.Writer;

        /**
         * Decodes a UserProtoRow message from the specified reader or buffer.
         * @param reader Reader or buffer to decode from
         * @param [length] Message length if known beforehand
         * @returns UserProtoRow
         * @throws {Error} If the payload is not a reader or valid buffer
         * @throws {$protobuf.util.ProtocolError} If required fields are missing
         */
        public static decode(reader: ($protobuf.Reader|Uint8Array), length?: number): users.UserProtoRow;

        /**
         * Decodes a UserProtoRow message from the specified reader or buffer, length delimited.
         * @param reader Reader or buffer to decode from
         * @returns UserProtoRow
         * @throws {Error} If the payload is not a reader or valid buffer
         * @throws {$protobuf.util.ProtocolError} If required fields are missing
         */
        public static decodeDelimited(reader: ($protobuf.Reader|Uint8Array)): users.UserProtoRow;

        /**
         * Verifies a UserProtoRow message.
         * @param message Plain object to verify
         * @returns `null` if valid, otherwise the reason why it is not
         */
        public static verify(message: { [k: string]: any }): (string|null);

        /**
         * Creates a UserProtoRow message from a plain object. Also converts values to their respective internal types.
         * @param object Plain object
         * @returns UserProtoRow
         */
        public static fromObject(object: { [k: string]: any }): users.UserProtoRow;

        /**
         * Creates a plain object from a UserProtoRow message. Also converts values to other types if specified.
         * @param message UserProtoRow
         * @param [options] Conversion options
         * @returns Plain object
         */
        public static toObject(message: users.UserProtoRow, options?: $protobuf.IConversionOptions): { [k: string]: any };

        /**
         * Converts this UserProtoRow to JSON.
         * @returns JSON object
         */
        public toJSON(): { [k: string]: any };

        /**
         * Gets the default type url for UserProtoRow
         * @param [typeUrlPrefix] your custom typeUrlPrefix(default "type.googleapis.com")
         * @returns The default type url
         */
        public static getTypeUrl(typeUrlPrefix?: string): string;
    }

    namespace UserProtoRow {

        /** Role enum. */
        enum Role {
            ROLE_ADMIN = 0,
            ROLE_CONTRIBUTOR = 1,
            ROLE_READER = 2,
            ROLE_EMPLOYEE = 3
        }
    }

    /** Properties of a UsersProto. */
    interface IUsersProto {

        /** UsersProto users */
        users?: (users.IUserProtoRow[]|null);
    }

    /** Represents a UsersProto. */
    class UsersProto implements IUsersProto {

        /**
         * Constructs a new UsersProto.
         * @param [properties] Properties to set
         */
        constructor(properties?: users.IUsersProto);

        /** UsersProto users. */
        public users: users.IUserProtoRow[];

        /**
         * Creates a new UsersProto instance using the specified properties.
         * @param [properties] Properties to set
         * @returns UsersProto instance
         */
        public static create(properties?: users.IUsersProto): users.UsersProto;

        /**
         * Encodes the specified UsersProto message. Does not implicitly {@link users.UsersProto.verify|verify} messages.
         * @param message UsersProto message or plain object to encode
         * @param [writer] Writer to encode to
         * @returns Writer
         */
        public static encode(message: users.IUsersProto, writer?: $protobuf.Writer): $protobuf.Writer;

        /**
         * Encodes the specified UsersProto message, length delimited. Does not implicitly {@link users.UsersProto.verify|verify} messages.
         * @param message UsersProto message or plain object to encode
         * @param [writer] Writer to encode to
         * @returns Writer
         */
        public static encodeDelimited(message: users.IUsersProto, writer?: $protobuf.Writer): $protobuf.Writer;

        /**
         * Decodes a UsersProto message from the specified reader or buffer.
         * @param reader Reader or buffer to decode from
         * @param [length] Message length if known beforehand
         * @returns UsersProto
         * @throws {Error} If the payload is not a reader or valid buffer
         * @throws {$protobuf.util.ProtocolError} If required fields are missing
         */
        public static decode(reader: ($protobuf.Reader|Uint8Array), length?: number): users.UsersProto;

        /**
         * Decodes a UsersProto message from the specified reader or buffer, length delimited.
         * @param reader Reader or buffer to decode from
         * @returns UsersProto
         * @throws {Error} If the payload is not a reader or valid buffer
         * @throws {$protobuf.util.ProtocolError} If required fields are missing
         */
        public static decodeDelimited(reader: ($protobuf.Reader|Uint8Array)): users.UsersProto;

        /**
         * Verifies a UsersProto message.
         * @param message Plain object to verify
         * @returns `null` if valid, otherwise the reason why it is not
         */
        public static verify(message: { [k: string]: any }): (string|null);

        /**
         * Creates a UsersProto message from a plain object. Also converts values to their respective internal types.
         * @param object Plain object
         * @returns UsersProto
         */
        public static fromObject(object: { [k: string]: any }): users.UsersProto;

        /**
         * Creates a plain object from a UsersProto message. Also converts values to other types if specified.
         * @param message UsersProto
         * @param [options] Conversion options
         * @returns Plain object
         */
        public static toObject(message: users.UsersProto, options?: $protobuf.IConversionOptions): { [k: string]: any };

        /**
         * Converts this UsersProto to JSON.
         * @returns JSON object
         */
        public toJSON(): { [k: string]: any };

        /**
         * Gets the default type url for UsersProto
         * @param [typeUrlPrefix] your custom typeUrlPrefix(default "type.googleapis.com")
         * @returns The default type url
         */
        public static getTypeUrl(typeUrlPrefix?: string): string;
    }
}

/** Namespace transactions. */
export namespace transactions {

    /** Properties of a TransactionRow. */
    interface ITransactionRow {

        /** TransactionRow createdAtUnixMs */
        createdAtUnixMs?: (number|Long|null);

        /** TransactionRow updatedAtUnixMs */
        updatedAtUnixMs?: (number|Long|null);

        /** TransactionRow transactionId */
        transactionId?: (number|null);

        /** TransactionRow dateId */
        dateId?: (number|null);

        /** TransactionRow companyId */
        companyId?: (number|null);

        /** TransactionRow title */
        title?: (string|null);

        /** TransactionRow description */
        description?: (string|null);

        /** TransactionRow createdBy */
        createdBy?: (Uint8Array|null);

        /** TransactionRow modifiedBy */
        modifiedBy?: (Uint8Array|null);

        /** TransactionRow columns */
        columns?: ({ [k: string]: number }|null);
    }

    /** Represents a TransactionRow. */
    class TransactionRow implements ITransactionRow {

        /**
         * Constructs a new TransactionRow.
         * @param [properties] Properties to set
         */
        constructor(properties?: transactions.ITransactionRow);

        /** TransactionRow createdAtUnixMs. */
        public createdAtUnixMs: (number|Long);

        /** TransactionRow updatedAtUnixMs. */
        public updatedAtUnixMs: (number|Long);

        /** TransactionRow transactionId. */
        public transactionId: number;

        /** TransactionRow dateId. */
        public dateId: number;

        /** TransactionRow companyId. */
        public companyId: number;

        /** TransactionRow title. */
        public title: string;

        /** TransactionRow description. */
        public description: string;

        /** TransactionRow createdBy. */
        public createdBy: Uint8Array;

        /** TransactionRow modifiedBy. */
        public modifiedBy: Uint8Array;

        /** TransactionRow columns. */
        public columns: { [k: string]: number };

        /**
         * Creates a new TransactionRow instance using the specified properties.
         * @param [properties] Properties to set
         * @returns TransactionRow instance
         */
        public static create(properties?: transactions.ITransactionRow): transactions.TransactionRow;

        /**
         * Encodes the specified TransactionRow message. Does not implicitly {@link transactions.TransactionRow.verify|verify} messages.
         * @param message TransactionRow message or plain object to encode
         * @param [writer] Writer to encode to
         * @returns Writer
         */
        public static encode(message: transactions.ITransactionRow, writer?: $protobuf.Writer): $protobuf.Writer;

        /**
         * Encodes the specified TransactionRow message, length delimited. Does not implicitly {@link transactions.TransactionRow.verify|verify} messages.
         * @param message TransactionRow message or plain object to encode
         * @param [writer] Writer to encode to
         * @returns Writer
         */
        public static encodeDelimited(message: transactions.ITransactionRow, writer?: $protobuf.Writer): $protobuf.Writer;

        /**
         * Decodes a TransactionRow message from the specified reader or buffer.
         * @param reader Reader or buffer to decode from
         * @param [length] Message length if known beforehand
         * @returns TransactionRow
         * @throws {Error} If the payload is not a reader or valid buffer
         * @throws {$protobuf.util.ProtocolError} If required fields are missing
         */
        public static decode(reader: ($protobuf.Reader|Uint8Array), length?: number): transactions.TransactionRow;

        /**
         * Decodes a TransactionRow message from the specified reader or buffer, length delimited.
         * @param reader Reader or buffer to decode from
         * @returns TransactionRow
         * @throws {Error} If the payload is not a reader or valid buffer
         * @throws {$protobuf.util.ProtocolError} If required fields are missing
         */
        public static decodeDelimited(reader: ($protobuf.Reader|Uint8Array)): transactions.TransactionRow;

        /**
         * Verifies a TransactionRow message.
         * @param message Plain object to verify
         * @returns `null` if valid, otherwise the reason why it is not
         */
        public static verify(message: { [k: string]: any }): (string|null);

        /**
         * Creates a TransactionRow message from a plain object. Also converts values to their respective internal types.
         * @param object Plain object
         * @returns TransactionRow
         */
        public static fromObject(object: { [k: string]: any }): transactions.TransactionRow;

        /**
         * Creates a plain object from a TransactionRow message. Also converts values to other types if specified.
         * @param message TransactionRow
         * @param [options] Conversion options
         * @returns Plain object
         */
        public static toObject(message: transactions.TransactionRow, options?: $protobuf.IConversionOptions): { [k: string]: any };

        /**
         * Converts this TransactionRow to JSON.
         * @returns JSON object
         */
        public toJSON(): { [k: string]: any };

        /**
         * Gets the default type url for TransactionRow
         * @param [typeUrlPrefix] your custom typeUrlPrefix(default "type.googleapis.com")
         * @returns The default type url
         */
        public static getTypeUrl(typeUrlPrefix?: string): string;
    }

    /** Properties of a TransactionTable. */
    interface ITransactionTable {

        /** TransactionTable rows */
        rows?: (transactions.ITransactionRow[]|null);
    }

    /** Represents a TransactionTable. */
    class TransactionTable implements ITransactionTable {

        /**
         * Constructs a new TransactionTable.
         * @param [properties] Properties to set
         */
        constructor(properties?: transactions.ITransactionTable);

        /** TransactionTable rows. */
        public rows: transactions.ITransactionRow[];

        /**
         * Creates a new TransactionTable instance using the specified properties.
         * @param [properties] Properties to set
         * @returns TransactionTable instance
         */
        public static create(properties?: transactions.ITransactionTable): transactions.TransactionTable;

        /**
         * Encodes the specified TransactionTable message. Does not implicitly {@link transactions.TransactionTable.verify|verify} messages.
         * @param message TransactionTable message or plain object to encode
         * @param [writer] Writer to encode to
         * @returns Writer
         */
        public static encode(message: transactions.ITransactionTable, writer?: $protobuf.Writer): $protobuf.Writer;

        /**
         * Encodes the specified TransactionTable message, length delimited. Does not implicitly {@link transactions.TransactionTable.verify|verify} messages.
         * @param message TransactionTable message or plain object to encode
         * @param [writer] Writer to encode to
         * @returns Writer
         */
        public static encodeDelimited(message: transactions.ITransactionTable, writer?: $protobuf.Writer): $protobuf.Writer;

        /**
         * Decodes a TransactionTable message from the specified reader or buffer.
         * @param reader Reader or buffer to decode from
         * @param [length] Message length if known beforehand
         * @returns TransactionTable
         * @throws {Error} If the payload is not a reader or valid buffer
         * @throws {$protobuf.util.ProtocolError} If required fields are missing
         */
        public static decode(reader: ($protobuf.Reader|Uint8Array), length?: number): transactions.TransactionTable;

        /**
         * Decodes a TransactionTable message from the specified reader or buffer, length delimited.
         * @param reader Reader or buffer to decode from
         * @returns TransactionTable
         * @throws {Error} If the payload is not a reader or valid buffer
         * @throws {$protobuf.util.ProtocolError} If required fields are missing
         */
        public static decodeDelimited(reader: ($protobuf.Reader|Uint8Array)): transactions.TransactionTable;

        /**
         * Verifies a TransactionTable message.
         * @param message Plain object to verify
         * @returns `null` if valid, otherwise the reason why it is not
         */
        public static verify(message: { [k: string]: any }): (string|null);

        /**
         * Creates a TransactionTable message from a plain object. Also converts values to their respective internal types.
         * @param object Plain object
         * @returns TransactionTable
         */
        public static fromObject(object: { [k: string]: any }): transactions.TransactionTable;

        /**
         * Creates a plain object from a TransactionTable message. Also converts values to other types if specified.
         * @param message TransactionTable
         * @param [options] Conversion options
         * @returns Plain object
         */
        public static toObject(message: transactions.TransactionTable, options?: $protobuf.IConversionOptions): { [k: string]: any };

        /**
         * Converts this TransactionTable to JSON.
         * @returns JSON object
         */
        public toJSON(): { [k: string]: any };

        /**
         * Gets the default type url for TransactionTable
         * @param [typeUrlPrefix] your custom typeUrlPrefix(default "type.googleapis.com")
         * @returns The default type url
         */
        public static getTypeUrl(typeUrlPrefix?: string): string;
    }
}
